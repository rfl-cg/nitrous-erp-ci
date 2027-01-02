-- SAAS-04: a empresa nova pode escolher plano, ciclo e serviços no cadastro. Nasce DESLIGADO: sem a chave «cadastro_planos» em
-- plataforma_config o cadastro é o de sempre. A escolha é um pedido registrado, não é cobrança nem liberação.
-- +goose Up

-- A função abaixo lê a chave como dona da migration (FORCE RLS): precisa da sua própria policy.
CREATE POLICY ler_cadastro_planos ON plataforma_config FOR SELECT TO CURRENT_USER USING (chave = 'cadastro_planos');
CREATE POLICY ler_servicos ON plataforma_servicos FOR SELECT TO CURRENT_USER USING (true);

CREATE TABLE plataforma_assinatura_pedidos (
  empresa_id      uuid PRIMARY KEY,
  plano           text NOT NULL,
  ciclo           text NOT NULL CHECK (ciclo IN ('mensal', 'anual')),
  servicos        text[] NOT NULL DEFAULT '{}',          -- só os que o plano não inclui, já com as dependências
  preco_plano     numeric CHECK (preco_plano IS NULL OR preco_plano >= 0),     -- do ciclo escolhido; NULL = preço não definido
  preco_servicos  numeric CHECK (preco_servicos IS NULL OR preco_servicos >= 0), -- soma mensal dos serviços; NULL = preço não definido
  cupom_id        uuid,
  criado_em       timestamptz NOT NULL
);

-- Repetição do cadastro (Idempotency-Key): só o resumo SHA-256 da chave, por 48 horas.
CREATE TABLE plataforma_cadastros (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(), -- o motor de retenção apaga por id
  hash        text NOT NULL UNIQUE,
  corpo       text NOT NULL,                              -- resumo do que foi enviado (sem a senha): outro corpo é recusado
  empresa_id  uuid NOT NULL,
  user_id     uuid NOT NULL,
  criado_em   timestamptz NOT NULL
);
CREATE INDEX plataforma_cadastros_criado_idx ON plataforma_cadastros (criado_em);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['plataforma_assinatura_pedidos', 'plataforma_cadastros'] LOOP
    EXECUTE format('REVOKE ALL ON %I FROM PUBLIC', t);
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
      EXECUTE format('REVOKE ALL ON %I FROM nitrous_app', t);
    END IF;
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY sys_console ON %I FOR SELECT TO nitrous_sys USING (true)', t);
    -- a gravação é só pelas funções abaixo, e só para a empresa da transação
    EXECUTE format('CREATE POLICY gravar ON %I FOR INSERT TO CURRENT_USER WITH CHECK (empresa_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd
GRANT SELECT ON plataforma_assinatura_pedidos TO nitrous_sys;
GRANT SELECT, DELETE ON plataforma_cadastros TO nitrous_sys;
CREATE POLICY sys_expurgar ON plataforma_cadastros FOR DELETE TO nitrous_sys USING (criado_em < now() - interval '48 hours');

-- +goose StatementBegin
CREATE FUNCTION app_cadastro_planos() RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT EXISTS (SELECT 1 FROM plataforma_config WHERE chave = 'cadastro_planos' AND valor = '1')
$$;
-- +goose StatementEnd

-- O catálogo público: só planos ativos e visíveis no cadastro e serviços ativos. Sem contagem de empresas nem item inativo.
-- +goose StatementBegin
CREATE FUNCTION app_cadastro_catalogo() RETURNS jsonb
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT jsonb_build_object(
    'teste_dias', app_teste_dias(),
    'planos', coalesce((
      SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
          'codigo', p.codigo, 'nome', p.nome, 'descricao', p.descricao,
          'preco_mensal', round(p.preco_mensal, 2)::text, 'preco_anual', round(p.preco_anual, 2)::text,
          'max_usuarios', p.max_usuarios, 'max_lojas', p.max_lojas, 'max_notas_mes', p.max_notas_mes, 'max_mensagens_mes', p.max_mensagens_mes,
          'destaque', p.destaque,
          'servicos', coalesce((SELECT jsonb_agg(s.codigo ORDER BY s.ordem, s.codigo) FROM plataforma_servicos s
                                 WHERE s.ativo AND (p.todos_servicos OR s.codigo = ANY (p.modulos))), '[]'::jsonb)
        )) ORDER BY p.ordem, p.codigo)
      FROM plataforma_planos p WHERE p.ativo AND p.visivel_cadastro), '[]'::jsonb),
    'servicos', coalesce((
      SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
          'codigo', s.codigo, 'nome', s.nome, 'descricao', s.descricao, 'preco_mensal', round(s.preco_mensal, 2)::text, 'depende', to_jsonb(s.depende)
        )) ORDER BY s.ordem, s.codigo)
      FROM plataforma_servicos s WHERE s.ativo), '[]'::jsonb))
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION app_assinatura_pedir(p_plano text, p_ciclo text, p_servicos text[], p_preco_plano numeric, p_preco_servicos numeric, p_cupom uuid, p_em timestamptz) RETURNS void
LANGUAGE sql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  INSERT INTO plataforma_assinatura_pedidos (empresa_id, plano, ciclo, servicos, preco_plano, preco_servicos, cupom_id, criado_em)
  VALUES (app_tenant(), p_plano, p_ciclo, p_servicos, p_preco_plano, p_preco_servicos, p_cupom, p_em)
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION app_cadastro_repeticao(p_hash text, p_corpo text, p_user uuid, p_em timestamptz) RETURNS void
LANGUAGE sql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  INSERT INTO plataforma_cadastros (hash, corpo, empresa_id, user_id, criado_em) VALUES (p_hash, p_corpo, app_tenant(), p_user, p_em) ON CONFLICT (hash) DO NOTHING
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION app_cadastro_planos(), app_cadastro_catalogo(), app_assinatura_pedir(text, text, text[], numeric, numeric, uuid, timestamptz), app_cadastro_repeticao(text, text, uuid, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_cadastro_planos(), app_cadastro_catalogo(), app_assinatura_pedir(text, text, text[], numeric, numeric, uuid, timestamptz), app_cadastro_repeticao(text, text, uuid, timestamptz) TO nitrous_app, nitrous_sys;

SELECT app_fk_tenant();

-- +goose Down
DROP FUNCTION app_cadastro_repeticao(text, text, uuid, timestamptz), app_assinatura_pedir(text, text, text[], numeric, numeric, uuid, timestamptz), app_cadastro_catalogo(), app_cadastro_planos();
DROP TABLE plataforma_cadastros, plataforma_assinatura_pedidos;
DROP POLICY ler_servicos ON plataforma_servicos;
DROP POLICY ler_cadastro_planos ON plataforma_config;
DELETE FROM plataforma_config WHERE chave = 'cadastro_planos';
