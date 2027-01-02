-- SAAS-05: cupons do Nitrous (assinatura da plataforma; os cupons das lojas são outra coisa). Nada é cobrado: o cupom amplia o teste, inclui um
-- serviço, libera a empresa sem pagamento ou só registra um desconto para quando a cobrança começar. Nenhuma empresa existente muda.
--
-- Quem avalia, trava, conta e aplica é o banco (SECURITY DEFINER): a prévia, o cadastro e o console usam a mesma avaliação.
-- +goose Up

CREATE TABLE plataforma_cupons (
  id            uuid PRIMARY KEY,
  codigo        text NOT NULL UNIQUE CHECK (codigo = upper(codigo) AND codigo ~ '^[A-Z0-9][A-Z0-9-]{3,31}$'),
  tipo          text NOT NULL CHECK (tipo IN ('percentual', 'valor', 'meses_gratis', 'preco_mantido', 'teste_ampliado', 'modulo_incluido', 'liberacao')),
  percentual    numeric CHECK (percentual > 0 AND percentual <= 100),
  valor         numeric CHECK (valor > 0 AND valor <= 1000000),
  meses         integer CHECK (meses BETWEEN 1 AND 60),
  dias          integer CHECK (dias BETWEEN 1 AND 365),
  servico       text,
  plano         text,
  ate           date,
  sem_prazo     boolean NOT NULL DEFAULT false,
  planos        text[] NOT NULL DEFAULT '{}',
  valido_de     date,
  valido_ate    date,
  max_usos      integer CHECK (max_usos BETWEEN 1 AND 100000),
  um_por_cnpj   boolean NOT NULL DEFAULT true,
  publico       text NOT NULL DEFAULT 'novas' CHECK (publico IN ('novas', 'todas')),
  acumulavel    boolean NOT NULL DEFAULT false,
  parceiro      text NOT NULL DEFAULT '' CHECK (char_length(parceiro) <= 80),
  estado        text NOT NULL DEFAULT 'ativo' CHECK (estado IN ('ativo', 'pausado', 'encerrado')),
  versao        integer NOT NULL DEFAULT 1,
  criado_em     timestamptz NOT NULL DEFAULT now(),
  atualizado_em timestamptz NOT NULL DEFAULT now(),
  -- a liberação sem pagamento é de uso único
  CHECK (tipo <> 'liberacao' OR (max_usos IS NOT DISTINCT FROM 1 AND plano IS NOT NULL))
);
CREATE INDEX plataforma_cupons_criado_idx ON plataforma_cupons (criado_em DESC);

CREATE TABLE plataforma_cupom_usos (
  id             uuid PRIMARY KEY,
  cupom_id       uuid NOT NULL REFERENCES plataforma_cupons (id),
  empresa_id     uuid NOT NULL,
  cnpj           text,
  -- cópia de um_por_cnpj e acumulavel no momento do uso
  unico          boolean NOT NULL,
  acumulavel     boolean NOT NULL,
  origem         text NOT NULL CHECK (origem IN ('cadastro', 'console')),
  beneficio      jsonb NOT NULL,
  em             timestamptz NOT NULL,
  inicio         date NOT NULL,
  fim            date,
  -- situação, plano e fim do teste antes e depois do uso, para a retirada desfazer só o que o cupom fez
  antes          jsonb,
  depois         jsonb,
  liberacao_id   uuid,
  retirado_em    timestamptz,
  retirado_por   uuid,
  retirado_motivo text,
  UNIQUE (cupom_id, empresa_id)
);
CREATE UNIQUE INDEX plataforma_cupom_usos_cnpj_uq ON plataforma_cupom_usos (cupom_id, cnpj) WHERE unico AND cnpj IS NOT NULL;
CREATE INDEX plataforma_cupom_usos_empresa_idx ON plataforma_cupom_usos (empresa_id);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['plataforma_cupons', 'plataforma_cupom_usos'] LOOP
    EXECUTE format('REVOKE ALL ON %I FROM PUBLIC', t);
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
      EXECUTE format('REVOKE ALL ON %I FROM nitrous_app', t);
    END IF;
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY sys_console ON %I FOR ALL TO nitrous_sys USING (true) WITH CHECK (true)', t);
    -- as funções SECURITY DEFINER abaixo travam e gravam como dono (FORCE RLS vale para o dono também)
    EXECUTE format('CREATE POLICY cupom_funcoes ON %I FOR ALL TO CURRENT_USER USING (true) WITH CHECK (true)', t);
  END LOOP;
END $$;
-- +goose StatementEnd
GRANT SELECT, INSERT, UPDATE, DELETE ON plataforma_cupons TO nitrous_sys;
GRANT SELECT, INSERT, UPDATE ON plataforma_cupom_usos TO nitrous_sys;
CREATE POLICY cupom_liberacoes ON plataforma_liberacoes FOR ALL TO CURRENT_USER USING (true) WITH CHECK (true);

-- Liberação sem pagamento não se transforma em outro benefício, nem o contrário: o código dela é sempre sorteado.
-- +goose StatementBegin
CREATE FUNCTION app_cupom_tipo_fixo() RETURNS trigger LANGUAGE plpgsql SET search_path = public, pg_temp AS $$
BEGIN
  IF (OLD.tipo = 'liberacao') IS DISTINCT FROM (NEW.tipo = 'liberacao') THEN
    RAISE EXCEPTION 'cupom de liberação não troca de tipo' USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER plataforma_cupons_tipo_fixo BEFORE UPDATE OF tipo ON plataforma_cupons FOR EACH ROW EXECUTE FUNCTION app_cupom_tipo_fixo();

-- A avaliação de um código. Devolve {ok:false, motivo} ou {ok:true, ...benefício}. p_travar segura a linha do cupom até o fim da transação
-- (os usos são contados depois da trava). Descontos: numeric com 2 casas, metade para cima, nunca acima do preço mensal.
-- +goose StatementBegin
CREATE FUNCTION app_cupom_avaliar(p_codigo text, p_plano text, p_ciclo text, p_cnpj text, p_agora timestamptz, p_novo boolean, p_empresa uuid, p_travar boolean)
RETURNS jsonb LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
  c        plataforma_cupons%ROWTYPE;
  hoje     date := (p_agora AT TIME ZONE 'America/Sao_Paulo')::date;
  v_preco  numeric;
  v_plano  text;
  v_nome   text;
  v_servico text;
  v_desc   numeric;
  v_fim    date;
  recusa   constant jsonb := '{"ok":false,"motivo":"indisponivel"}';
BEGIN
  IF p_travar THEN
    SELECT * INTO c FROM plataforma_cupons WHERE codigo = p_codigo FOR UPDATE;
  ELSE
    SELECT * INTO c FROM plataforma_cupons WHERE codigo = p_codigo;
  END IF;
  IF NOT FOUND OR c.estado <> 'ativo'
     OR hoje < coalesce(c.valido_de, hoje) OR hoje > coalesce(c.valido_ate, hoje)
     OR (NOT p_novo AND c.publico <> 'todas')
     OR (cardinality(c.planos) > 0 AND NOT coalesce(p_plano, '') = ANY (c.planos))
     OR (c.max_usos IS NOT NULL AND (SELECT count(*) FROM plataforma_cupom_usos u WHERE u.cupom_id = c.id) >= c.max_usos) THEN
    RETURN recusa;
  END IF;
  IF c.um_por_cnpj THEN
    IF coalesce(p_cnpj, '') = '' THEN
      IF p_travar THEN RETURN '{"ok":false,"motivo":"cnpj_obrigatorio"}'; END IF;
    ELSIF EXISTS (SELECT 1 FROM plataforma_cupom_usos u WHERE u.cupom_id = c.id AND u.cnpj = p_cnpj) THEN
      RETURN '{"ok":false,"motivo":"cnpj_usado"}';
    END IF;
  END IF;
  IF p_empresa IS NOT NULL THEN
    IF EXISTS (SELECT 1 FROM plataforma_cupom_usos u WHERE u.cupom_id = c.id AND u.empresa_id = p_empresa) THEN
      RETURN '{"ok":false,"motivo":"ja_usado"}';
    END IF;
    -- cupons só acumulam quando os dois permitem
    IF EXISTS (SELECT 1 FROM plataforma_cupom_usos u WHERE u.empresa_id = p_empresa AND u.retirado_em IS NULL
               AND (u.fim IS NULL OR u.fim >= hoje) AND NOT (u.acumulavel AND c.acumulavel)) THEN
      RETURN '{"ok":false,"motivo":"acumulo"}';
    END IF;
  END IF;
  -- prévia e cadastro: a empresa nova já recebe o teste padrão, e o cupom precisa passar dele
  IF p_novo AND p_empresa IS NULL AND c.tipo = 'teste_ampliado' AND c.dias <= app_teste_dias() THEN
    RETURN '{"ok":false,"motivo":"teste_menor"}';
  END IF;
  IF c.tipo IN ('percentual', 'valor', 'meses_gratis', 'preco_mantido') AND p_ciclo = 'anual' THEN
    RETURN '{"ok":false,"motivo":"ciclo"}';
  END IF;

  v_plano := coalesce(c.plano, p_plano);
  IF c.tipo = 'liberacao' THEN
    SELECT p.nome INTO v_nome FROM plataforma_planos p WHERE p.codigo = c.plano AND p.ativo;
    IF NOT FOUND THEN RETURN recusa; END IF;
  END IF;
  SELECT p.preco_mensal INTO v_preco FROM plataforma_planos p WHERE p.codigo = v_plano;
  IF c.tipo = 'modulo_incluido' THEN
    SELECT s.nome INTO v_servico FROM plataforma_servicos s WHERE s.codigo = c.servico AND s.ativo;
    IF NOT FOUND THEN RETURN recusa; END IF;
  END IF;
  v_desc := CASE c.tipo
    WHEN 'percentual' THEN round(v_preco * c.percentual / 100, 2)
    WHEN 'valor' THEN round(least(c.valor, v_preco), 2)
    WHEN 'meses_gratis' THEN round(v_preco, 2)
  END;
  v_fim := CASE
    WHEN c.sem_prazo THEN NULL
    WHEN c.tipo = 'teste_ampliado' THEN hoje + c.dias
    WHEN c.ate IS NOT NULL THEN c.ate
    WHEN c.meses IS NOT NULL THEN (hoje + make_interval(months => c.meses))::date
  END;
  IF v_fim < hoje THEN RETURN recusa; END IF;

  RETURN jsonb_build_object('ok', true, 'id', c.id, 'tipo', c.tipo, 'percentual', c.percentual::text, 'valor', c.valor::text, 'meses', c.meses,
    'dias', c.dias, 'servico', c.servico, 'servico_nome', v_servico, 'plano', c.plano, 'plano_nome', v_nome, 'ate', v_fim, 'sem_prazo', c.sem_prazo,
    'desconto', v_desc::text, 'um_por_cnpj', c.um_por_cnpj, 'acumulavel', c.acumulavel, 'codigo', c.codigo);
END
$$;
-- +goose StatementEnd

-- Aplica o cupom a uma empresa, na transação de quem chama: trava, confere, registra o uso e concede o benefício.
-- +goose StatementBegin
CREATE FUNCTION app_cupom_usar(p_empresa uuid, p_codigo text, p_plano text, p_ciclo text, p_cnpj text, p_agora timestamptz, p_novo boolean)
RETURNS jsonb LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
  r       jsonb;
  t       record;
  hoje    date := (p_agora AT TIME ZONE 'America/Sao_Paulo')::date;
  v_sit   text;
  v_plano text;
  v_teste timestamptz;
  v_antes jsonb;
  v_depois jsonb;
  v_fim   date;
  v_fim_ts timestamptz;
  v_lib   uuid;
BEGIN
  SELECT situacao, plano, teste_ate, created_at INTO t FROM tenants WHERE id = p_empresa FOR UPDATE;
  IF NOT FOUND THEN RETURN '{"ok":false,"motivo":"empresa"}'; END IF;
  -- cupom de empresa nova só vale para a empresa criada nesta mesma transação
  IF p_novo AND t.created_at IS DISTINCT FROM transaction_timestamp() THEN RETURN '{"ok":false,"motivo":"indisponivel"}'; END IF;
  r := app_cupom_avaliar(p_codigo, p_plano, p_ciclo, p_cnpj, p_agora, p_novo, p_empresa, true);
  IF NOT (r ->> 'ok')::boolean THEN RETURN r; END IF;
  IF t.situacao IN ('suspensa', 'cancelada') THEN RETURN '{"ok":false,"motivo":"empresa"}'; END IF;

  v_sit := t.situacao;
  v_plano := t.plano;
  v_teste := t.teste_ate;
  v_fim := (r ->> 'ate')::date;
  -- «até dd/mm» vale o dia inteiro em Brasília
  v_fim_ts := CASE WHEN v_fim IS NOT NULL THEN (v_fim + 1)::timestamp AT TIME ZONE 'America/Sao_Paulo' END;

  IF r ->> 'tipo' = 'teste_ampliado' THEN
    IF t.situacao <> 'teste' THEN RETURN '{"ok":false,"motivo":"so_teste"}'; END IF;
    v_teste := p_agora + make_interval(days => (r ->> 'dias')::integer);
    -- período que não passa do atual (ou empresa sem data final) não consome o uso. Compara o dia em Brasília: horas a mais não são ganho.
    IF t.teste_ate IS NULL OR (v_teste AT TIME ZONE 'America/Sao_Paulo')::date <= (t.teste_ate AT TIME ZONE 'America/Sao_Paulo')::date THEN RETURN '{"ok":false,"motivo":"teste_menor"}'; END IF;
  ELSIF r ->> 'tipo' = 'liberacao' THEN
    -- um benefício nunca deixa a empresa pior: a ativa não recebe liberação, e o teste nunca encurta
    IF t.situacao <> 'teste' THEN RETURN '{"ok":false,"motivo":"ativa"}'; END IF;
    v_plano := r ->> 'plano';
    v_sit := CASE WHEN v_fim IS NULL THEN 'ativa' ELSE 'teste' END;
    v_teste := CASE WHEN v_fim IS NULL OR t.teste_ate IS NULL THEN NULL ELSE greatest(t.teste_ate, v_fim_ts) END;
  ELSIF r ->> 'tipo' = 'modulo_incluido' THEN
    INSERT INTO plataforma_liberacoes AS l (id, empresa_id, servico, origem, ate, motivo)
    VALUES (gen_random_uuid(), p_empresa, r ->> 'servico', 'cupom', v_fim_ts, 'Cupom ' || (r ->> 'codigo'))
    ON CONFLICT (empresa_id, servico, origem) WHERE revogado_em IS NULL
    DO UPDATE SET ate = CASE WHEN l.ate IS NULL OR excluded.ate IS NULL THEN NULL ELSE greatest(l.ate, excluded.ate) END
    RETURNING l.id INTO v_lib;
  END IF;

  IF (v_sit, v_plano, v_teste) IS DISTINCT FROM (t.situacao, t.plano, t.teste_ate) THEN
    v_antes := jsonb_build_object('situacao', t.situacao, 'plano', t.plano, 'teste_ate', t.teste_ate);
    v_depois := jsonb_build_object('situacao', v_sit, 'plano', v_plano, 'teste_ate', v_teste);
    UPDATE tenants SET situacao = v_sit, plano = v_plano, teste_ate = v_teste,
      situacao_em = CASE WHEN situacao IS DISTINCT FROM v_sit THEN now() ELSE situacao_em END
    WHERE id = p_empresa;
    -- as condições congeladas do plano anterior ficam guardadas: só valem enquanto o plano é o delas (app_contrato_empresa), e voltam na retirada
  END IF;

  INSERT INTO plataforma_cupom_usos (id, cupom_id, empresa_id, cnpj, unico, acumulavel, origem, beneficio, em, inicio, fim, antes, depois, liberacao_id)
  VALUES (gen_random_uuid(), (r ->> 'id')::uuid, p_empresa, nullif(p_cnpj, ''), (r ->> 'um_por_cnpj')::boolean, (r ->> 'acumulavel')::boolean,
    CASE WHEN p_novo THEN 'cadastro' ELSE 'console' END, r - 'ok' - 'um_por_cnpj' - 'acumulavel' - 'codigo', p_agora, hoje, v_fim, v_antes, v_depois, v_lib);
  RETURN r;
END
$$;
-- +goose StatementEnd

-- Prévia pública: não trava, não reserva e não grava.
-- +goose StatementBegin
CREATE FUNCTION app_cupom_conferir(p_codigo text, p_plano text, p_ciclo text, p_cnpj text, p_agora timestamptz) RETURNS jsonb
LANGUAGE sql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT app_cupom_avaliar(p_codigo, p_plano, p_ciclo, p_cnpj, p_agora, true, NULL, false)
$$;
-- +goose StatementEnd

-- Cadastro de empresa nova: só a própria empresa (app_tenant()), recém-criada nesta transação.
-- +goose StatementBegin
CREATE FUNCTION app_cupom_resgatar(p_codigo text, p_plano text, p_ciclo text, p_cnpj text, p_agora timestamptz) RETURNS jsonb
LANGUAGE sql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT app_cupom_usar(app_tenant(), p_codigo, p_plano, p_ciclo, p_cnpj, p_agora, true)
$$;
-- +goose StatementEnd

-- O dono aplica a uma empresa existente, com o plano e o CNPJ que ela já tem.
-- +goose StatementBegin
CREATE FUNCTION app_console_cupom_aplicar(p_empresa uuid, p_codigo text, p_agora timestamptz) RETURNS jsonb
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
  anterior text := current_setting('app.tenant_id', true);
  v_plano  text;
  v_cnpj   text;
  r        jsonb;
BEGIN
  PERFORM set_config('app.tenant_id', p_empresa::text, true);
  SELECT plano INTO v_plano FROM tenants WHERE id = p_empresa;
  SELECT upper(regexp_replace(cnpj, '[^0-9A-Za-z]', '', 'g')) INTO v_cnpj FROM lojas
    WHERE tenant_id = p_empresa AND coalesce(cnpj, '') <> '' ORDER BY created_at, id LIMIT 1;
  r := app_cupom_usar(p_empresa, p_codigo, v_plano, 'mensal', coalesce(v_cnpj, ''), p_agora, false);
  PERFORM set_config('app.tenant_id', coalesce(anterior, ''), true);
  RETURN r;
END
$$;
-- +goose StatementEnd

-- «Retirar benefício»: devolve a situação, o plano e o teste de antes SÓ se a empresa continua como o cupom a deixou; a liberação de serviço
-- encolhe para o que os outros usos ainda dão. A isenção de limites (sem_limites) nunca muda.
-- +goose StatementBegin
CREATE FUNCTION app_console_cupom_retirar(p_uso uuid, p_agora timestamptz, p_quem uuid, p_motivo text) RETURNS jsonb
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
  u        plataforma_cupom_usos%ROWTYPE;
  anterior text := current_setting('app.tenant_id', true);
  t        record;
  restaurado boolean := true;
  v_posterior text;
BEGIN
  SELECT * INTO u FROM plataforma_cupom_usos WHERE id = p_uso FOR UPDATE;
  IF NOT FOUND THEN RETURN '{"ok":false,"motivo":"nao_encontrado"}'; END IF;
  IF u.retirado_em IS NOT NULL THEN RETURN '{"ok":false,"motivo":"ja_retirado"}'; END IF;
  -- quem mexeu na situação, no plano ou no teste sai na ordem inversa: senão o mais novo devolveria o benefício já retirado
  IF u.depois IS NOT NULL THEN
    SELECT c.codigo INTO v_posterior FROM plataforma_cupom_usos o JOIN plataforma_cupons c ON c.id = o.cupom_id
      WHERE o.empresa_id = u.empresa_id AND o.retirado_em IS NULL AND o.depois IS NOT NULL AND (o.em, o.id) > (u.em, u.id)
      ORDER BY o.em DESC, o.id DESC LIMIT 1;
    IF FOUND THEN RETURN jsonb_build_object('ok', false, 'motivo', 'ordem', 'codigo', v_posterior); END IF;
  END IF;
  UPDATE plataforma_cupom_usos SET retirado_em = p_agora, retirado_por = p_quem, retirado_motivo = p_motivo WHERE id = p_uso;

  IF u.depois IS NOT NULL THEN
    PERFORM set_config('app.tenant_id', u.empresa_id::text, true);
    SELECT situacao, plano, teste_ate INTO t FROM tenants WHERE id = u.empresa_id FOR UPDATE;
    IF t.situacao = u.depois ->> 'situacao' AND t.plano = u.depois ->> 'plano' AND t.teste_ate IS NOT DISTINCT FROM (u.depois ->> 'teste_ate')::timestamptz
      AND EXISTS (SELECT 1 FROM plataforma_planos WHERE codigo = u.antes ->> 'plano') THEN
      UPDATE tenants SET situacao = u.antes ->> 'situacao', plano = u.antes ->> 'plano', teste_ate = (u.antes ->> 'teste_ate')::timestamptz,
        situacao_em = CASE WHEN situacao IS DISTINCT FROM u.antes ->> 'situacao' THEN now() ELSE situacao_em END
      WHERE id = u.empresa_id;
    ELSE
      restaurado := false;
    END IF;
    PERFORM set_config('app.tenant_id', coalesce(anterior, ''), true);
  END IF;

  IF u.liberacao_id IS NOT NULL THEN
    IF EXISTS (SELECT 1 FROM plataforma_cupom_usos o WHERE o.liberacao_id = u.liberacao_id AND o.retirado_em IS NULL) THEN
      UPDATE plataforma_liberacoes SET ate = (
        SELECT CASE WHEN bool_or(o.fim IS NULL) THEN NULL ELSE (max(o.fim) + 1)::timestamp AT TIME ZONE 'America/Sao_Paulo' END
        FROM plataforma_cupom_usos o WHERE o.liberacao_id = u.liberacao_id AND o.retirado_em IS NULL)
      WHERE id = u.liberacao_id;
    ELSE
      UPDATE plataforma_liberacoes SET revogado_em = p_agora, revogado_por = p_quem, revogacao_motivo = p_motivo
      WHERE id = u.liberacao_id AND revogado_em IS NULL;
    END IF;
  END IF;
  RETURN jsonb_build_object('ok', true, 'empresa_id', u.empresa_id, 'cupom_id', u.cupom_id, 'restaurado', restaurado);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION app_cupom_avaliar(text, text, text, text, timestamptz, boolean, uuid, boolean), app_cupom_usar(uuid, text, text, text, text, timestamptz, boolean),
  app_cupom_conferir(text, text, text, text, timestamptz), app_cupom_resgatar(text, text, text, text, timestamptz),
  app_console_cupom_aplicar(uuid, text, timestamptz), app_console_cupom_retirar(uuid, timestamptz, uuid, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_cupom_conferir(text, text, text, text, timestamptz) TO nitrous_app, nitrous_sys;
GRANT EXECUTE ON FUNCTION app_cupom_resgatar(text, text, text, text, timestamptz) TO nitrous_app;
GRANT EXECUTE ON FUNCTION app_console_cupom_aplicar(uuid, text, timestamptz), app_console_cupom_retirar(uuid, timestamptz, uuid, text) TO nitrous_sys;

SELECT app_fk_tenant();

-- +goose Down
DROP FUNCTION app_console_cupom_retirar(uuid, timestamptz, uuid, text), app_console_cupom_aplicar(uuid, text, timestamptz),
  app_cupom_resgatar(text, text, text, text, timestamptz), app_cupom_conferir(text, text, text, text, timestamptz),
  app_cupom_usar(uuid, text, text, text, text, timestamptz, boolean), app_cupom_avaliar(text, text, text, text, timestamptz, boolean, uuid, boolean);
DROP POLICY cupom_liberacoes ON plataforma_liberacoes;
DROP TABLE plataforma_cupom_usos, plataforma_cupons;
DROP FUNCTION app_cupom_tipo_fixo();
