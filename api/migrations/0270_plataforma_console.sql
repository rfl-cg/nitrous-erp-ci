-- CD-00 a CD-07: Console do dono (docs/modulos/console-dono.md). Leitura entre empresas SÓ pelo papel nitrous_sys (sem superusuário e sem
-- BYPASSRLS), só nas colunas listadas aqui e só de forma agregada: nenhuma coluna com dado de cliente final (nome, CPF, valor de venda)
-- é liberada. O papel da aplicação (nitrous_app) não ganha nada: nenhuma rota de empresa enxerga os dados da plataforma.
-- +goose Up

-- ---------- Situação comercial da empresa (CD-02) ----------
-- «situacao» e «plano» já são da empresa; ficam no próprio tenants (cada empresa lê só a sua linha, policy tenant_self).
-- Empresas que já existem continuam «ativa»; as novas entram em «teste» (teste_ate, definido pelo cadastro). O fim do teste NÃO bloqueia
-- ninguém sozinho: quem decide é o dono, pelo console (suspender).
ALTER TABLE tenants
  ADD COLUMN situacao    text NOT NULL DEFAULT 'ativa' CHECK (situacao IN ('teste', 'ativa', 'suspensa', 'cancelada')),
  ADD COLUMN plano       text NOT NULL DEFAULT 'essencial' CHECK (plano IN ('essencial', 'pro', 'plus')),
  ADD COLUMN teste_ate   timestamptz,
  ADD COLUMN situacao_em timestamptz NOT NULL DEFAULT now();

-- O nitrous_sys NÃO ganha colunas de tenants (o TestIsolamentoEventosTempo exige que ele não leia tenants.nome): o console lê e muda a situação
-- pelas funções SECURITY DEFINER do fim deste arquivo (app_console_tenants, app_console_tenant_travar, app_console_tenant_atualizar).

-- ---------- Leitura entre empresas: SÓ por funções com colunas fixas ----------
-- O nitrous_sys NÃO ganha SELECT em tabela de negócio (o TestS02PapelSysSemPoderes exige que ele não leia pedidos etc.). O console lê estas
-- colunas, sem dado de cliente final, pelas funções SECURITY DEFINER do fim do arquivo (app_console_pedidos, app_console_notas_fiscais...).

-- A última migration aplicada (versão em produção, CD-03): a tabela do goose não tem dado de empresa.
GRANT SELECT ON goose_db_version TO nitrous_sys;

-- ---------- Tabelas da PLATAFORMA (sem tenant_id, de propósito) ----------
-- Pertencem ao dono do produto, não a uma empresa: por isso não têm tenant_id nem a policy tenant_isolation, e ficam fora do teste
-- de isolamento por empresa. A defesa é o contrário: nitrous_app NÃO tem nenhum privilégio nelas (o ALTER DEFAULT PRIVILEGES da
-- migration 0003 daria tudo; o REVOKE abaixo tira) e só nitrous_sys acessa, com a policy sys_console. As colunas de empresa chamam-se
-- «empresa_id» (e não tenant_id) de propósito, e nunca têm chave estrangeira composta.

-- Registro de auditoria do console: quem, o quê, em qual empresa, por quê, quando e de onde. Só se acrescenta; ninguém apaga nem edita.
CREATE TABLE plataforma_auditoria (
  id           uuid PRIMARY KEY,
  ocorrido_em  timestamptz NOT NULL DEFAULT now(),
  ator_id      uuid NOT NULL,
  ator_email   text NOT NULL,
  acao         text NOT NULL,
  alvo_tipo    text NOT NULL DEFAULT '',
  empresa_id   uuid,
  alvo_nome    text NOT NULL DEFAULT '',
  motivo       text NOT NULL DEFAULT '',
  dados        jsonb,
  ip           text NOT NULL DEFAULT '',
  navegador    text NOT NULL DEFAULT ''
);
CREATE INDEX plataforma_auditoria_ocorrido ON plataforma_auditoria (ocorrido_em DESC);

-- Entradas no console por sessão (a família do refresh token): a primeira vez de cada uma gera o aviso por e-mail ao dono.
CREATE TABLE plataforma_sessoes (
  familia_id  uuid PRIMARY KEY,
  user_id     uuid NOT NULL,
  email       text NOT NULL,
  ip          text NOT NULL DEFAULT '',
  navegador   text NOT NULL DEFAULT '',
  entrou_em   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX plataforma_sessoes_entrou ON plataforma_sessoes (entrou_em DESC);

-- Amostras da VPS e da API: 1 por minuto (guardadas 7 dias) e 1 por hora (90 dias). Os números de requisições e de latência vêm do
-- contador em memória da API (uma instância só); a VPS, do /proc do host.
CREATE TABLE plataforma_metricas (
  resolucao     text NOT NULL CHECK (resolucao IN ('min', 'hora')),
  coletado_em   timestamptz NOT NULL,
  cpu_pct       real,
  mem_total     bigint,
  mem_usada     bigint,
  disco_total   bigint,
  disco_usado   bigint,
  load1         real,
  rede_rx_bps   bigint,
  rede_tx_bps   bigint,
  reqs          integer NOT NULL DEFAULT 0,
  erros_5xx     integer NOT NULL DEFAULT 0,
  p50_ms        integer,
  p95_ms        integer,
  PRIMARY KEY (resolucao, coletado_em)
);

-- Configurações do console (datas de vencimento da VPS e do domínio, entre outras): chave e valor.
CREATE TABLE plataforma_config (
  chave          text PRIMARY KEY,
  valor          text NOT NULL,
  atualizado_em  timestamptz NOT NULL DEFAULT now()
);
INSERT INTO plataforma_config (chave, valor) VALUES ('vps_vence_em', '2026-12-16');

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['plataforma_auditoria', 'plataforma_sessoes', 'plataforma_metricas', 'plataforma_config'] LOOP
    EXECUTE format('REVOKE ALL ON %I FROM PUBLIC', t);
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
      EXECUTE format('REVOKE ALL ON %I FROM nitrous_app', t);
    END IF;
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY sys_console ON %I FOR ALL TO nitrous_sys USING (true) WITH CHECK (true)', t);
  END LOOP;
END $$;
-- +goose StatementEnd
GRANT SELECT, INSERT ON plataforma_auditoria TO nitrous_sys;
GRANT SELECT, INSERT ON plataforma_sessoes TO nitrous_sys;
GRANT SELECT, INSERT, UPDATE, DELETE ON plataforma_metricas TO nitrous_sys;
GRANT SELECT, INSERT, UPDATE ON plataforma_config TO nitrous_sys;

-- ---------- Funções do Postgres que o console usa (SECURITY DEFINER: devolvem só números) ----------

-- Tamanho estimado de cada empresa: para cada tabela com tenant_id, o tamanho total da tabela repartido pela fração de linhas da
-- empresa. Não devolve nenhum conteúdo, só (empresa, bytes).
-- +goose StatementBegin
CREATE FUNCTION app_console_tamanho_empresas() RETURNS TABLE (empresa_id uuid, bytes bigint)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
  r record;
  total bigint;
BEGIN
  CREATE TEMP TABLE IF NOT EXISTS _console_tam (empresa_id uuid, bytes numeric) ON COMMIT DROP;
  TRUNCATE _console_tam;
  FOR r IN
    SELECT c.oid, c.relname FROM pg_class c
    JOIN pg_attribute a ON a.attrelid = c.oid AND a.attname = 'tenant_id' AND NOT a.attisdropped
    WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r', 'p')
  LOOP
    EXECUTE format('SELECT count(*) FROM %I', r.relname) INTO total;
    CONTINUE WHEN total = 0;
    EXECUTE format('INSERT INTO _console_tam SELECT tenant_id, count(*)::numeric / %s * pg_total_relation_size(%L::regclass) FROM %I GROUP BY tenant_id',
                   total, r.relname, r.relname);
  END LOOP;
  RETURN QUERY SELECT t.empresa_id, sum(t.bytes)::bigint FROM _console_tam t GROUP BY t.empresa_id;
END $$;
-- +goose StatementEnd

-- Conexões abertas por estado (sem nenhum texto de consulta).
-- +goose StatementBegin
CREATE FUNCTION app_console_conexoes() RETURNS TABLE (estado text, total integer, maximo integer)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT coalesce(state, 'sem estado'), count(*)::integer, current_setting('max_connections')::integer
  FROM pg_stat_activity WHERE datname = current_database() GROUP BY state
$$;
-- +goose StatementEnd

-- Consultas mais lentas, quando a extensão pg_stat_statements está instalada (o texto já vem normalizado: sem valores).
-- Sem a extensão, devolve vazio, e o console mostra «indisponível».
-- +goose StatementBegin
CREATE FUNCTION app_console_consultas_lentas(p_limite integer) RETURNS TABLE (consulta text, chamadas bigint, media_ms double precision, total_ms double precision)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_stat_statements') THEN
    RETURN;
  END IF;
  RETURN QUERY EXECUTE format('SELECT left(query, 160), calls, mean_exec_time, total_exec_time FROM pg_stat_statements
    WHERE dbid = (SELECT oid FROM pg_database WHERE datname = current_database()) ORDER BY total_exec_time DESC LIMIT %s', greatest(1, least(p_limite, 50)));
END $$;
-- +goose StatementEnd

-- Maiores tabelas (nome e tamanho; sem conteúdo).
-- +goose StatementBegin
CREATE FUNCTION app_console_maiores_tabelas(p_limite integer) RETURNS TABLE (tabela text, bytes bigint, linhas bigint)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT c.relname::text, pg_total_relation_size(c.oid), greatest(c.reltuples, 0)::bigint
  FROM pg_class c WHERE c.relnamespace = 'public'::regnamespace AND c.relkind = 'r'
  ORDER BY pg_total_relation_size(c.oid) DESC LIMIT greatest(1, least(p_limite, 50))
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION app_console_tamanho_empresas(), app_console_conexoes(), app_console_consultas_lentas(integer), app_console_maiores_tabelas(integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_console_tamanho_empresas(), app_console_conexoes(), app_console_consultas_lentas(integer), app_console_maiores_tabelas(integer) TO nitrous_sys;

-- ---------- Empresas (tenants) pelo console: só por funções ----------
-- +goose StatementBegin
CREATE FUNCTION app_console_tenants() RETURNS TABLE (id uuid, nome text, created_at timestamptz, situacao text, plano text, teste_ate timestamptz, situacao_em timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT t.id, t.nome, t.created_at, t.situacao, t.plano, t.teste_ate, t.situacao_em FROM tenants t
$$;
-- +goose StatementEnd

-- Trava a empresa (FOR UPDATE vale até o fim da transação do chamador) e devolve o que a ação precisa.
-- +goose StatementBegin
CREATE FUNCTION app_console_tenant_travar(p_id uuid) RETURNS TABLE (nome text, situacao text, plano text, teste_ate timestamptz)
LANGUAGE sql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT t.nome, t.situacao, t.plano, t.teste_ate FROM tenants t WHERE t.id = p_id FOR UPDATE
$$;
-- +goose StatementEnd

-- Única escrita do console em tenants: situação, plano e fim do teste (situacao_em só muda quando a situação muda). Os CHECKs da tabela valem.
-- +goose StatementBegin
CREATE FUNCTION app_console_tenant_atualizar(p_id uuid, p_situacao text, p_plano text, p_teste_ate timestamptz) RETURNS void
LANGUAGE sql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  UPDATE tenants SET situacao_em = CASE WHEN situacao IS DISTINCT FROM p_situacao THEN now() ELSE situacao_em END,
         situacao = p_situacao, plano = p_plano, teste_ate = p_teste_ate WHERE id = p_id
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION app_console_tenants(), app_console_tenant_travar(uuid), app_console_tenant_atualizar(uuid, text, text, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_console_tenants(), app_console_tenant_travar(uuid), app_console_tenant_atualizar(uuid, text, text, timestamptz) TO nitrous_sys;

-- Colunas fixas (sem nome de cliente, CPF ou valor de venda) das tabelas que o console conta. Cada função devolve só estas colunas.
-- +goose StatementBegin
CREATE FUNCTION app_console_lojas() RETURNS TABLE (id uuid, tenant_id uuid, nome text, razao_social text, cnpj text, ativo boolean, created_at timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT id, tenant_id, nome, razao_social, cnpj, ativo, created_at FROM lojas
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION app_console_pedidos() RETURNS TABLE (tenant_id uuid, created_at timestamptz, etapa text, deleted_at timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT tenant_id, created_at, etapa, deleted_at FROM pedidos
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION app_console_notas_fiscais() RETURNS TABLE (tenant_id uuid, loja_id uuid, modelo smallint, status text, cstat integer, motivo text, emissao timestamptz, forma_emissao smallint, contingencia_em timestamptz, normal_enviada_em timestamptz, autorizada_em timestamptz, simulado boolean, deleted_at timestamptz, created_at timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT tenant_id, loja_id, modelo, status, cstat, motivo, emissao, forma_emissao, contingencia_em, normal_enviada_em, autorizada_em, simulado, deleted_at, created_at FROM notas_fiscais
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION app_console_notas_servico() RETURNS TABLE (tenant_id uuid, status text, emissao timestamptz, simulada boolean, deleted_at timestamptz, created_at timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT tenant_id, status, emissao, simulada, deleted_at, created_at FROM notas_servico
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION app_console_fiscal_certificados() RETURNS TABLE (tenant_id uuid, loja_id uuid, tipo text, valido_ate timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT tenant_id, loja_id, tipo, valido_ate FROM fiscal_certificados
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION app_console_fiscal_lojas() RETURNS TABLE (tenant_id uuid, loja_id uuid, cidade text, uf text, nfce_id_token text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT tenant_id, loja_id, cidade, uf, nfce_id_token FROM fiscal_lojas
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION app_console_ia_gastos() RETURNS TABLE (tenant_id uuid, dia date, estado text, origem text, modelo text, custo_microusd bigint, tokens_entrada integer, tokens_cache integer, tokens_saida integer, created_at timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT tenant_id, dia, estado, origem, modelo, custo_microusd, tokens_entrada, tokens_cache, tokens_saida, created_at FROM ia_gastos
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION app_console_ia_config() RETURNS TABLE (tenant_id uuid, ia_ligada boolean, teto_diario_microusd bigint)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT tenant_id, ia_ligada, teto_diario_microusd FROM ia_config
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION app_console_msg_outbox() RETURNS TABLE (tenant_id uuid, canal_tipo text, estado text, atualizado_em timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT tenant_id, canal_tipo, estado, atualizado_em FROM msg_outbox
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION app_console_lojas(), app_console_pedidos(), app_console_notas_fiscais(), app_console_notas_servico(), app_console_fiscal_certificados(), app_console_fiscal_lojas(), app_console_ia_gastos(), app_console_ia_config(), app_console_msg_outbox() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_console_lojas(), app_console_pedidos(), app_console_notas_fiscais(), app_console_notas_servico(), app_console_fiscal_certificados(), app_console_fiscal_lojas(), app_console_ia_gastos(), app_console_ia_config(), app_console_msg_outbox() TO nitrous_sys;

-- +goose Down
DROP FUNCTION app_console_lojas(), app_console_pedidos(), app_console_notas_fiscais(), app_console_notas_servico(), app_console_fiscal_certificados(), app_console_fiscal_lojas(), app_console_ia_gastos(), app_console_ia_config(), app_console_msg_outbox();
DROP FUNCTION app_console_tenant_atualizar(uuid, text, text, timestamptz), app_console_tenant_travar(uuid), app_console_tenants();
DROP FUNCTION app_console_maiores_tabelas(integer), app_console_consultas_lentas(integer), app_console_conexoes(), app_console_tamanho_empresas();
DROP TABLE plataforma_config, plataforma_metricas, plataforma_sessoes, plataforma_auditoria;
ALTER TABLE tenants DROP COLUMN situacao_em, DROP COLUMN teste_ate, DROP COLUMN plano, DROP COLUMN situacao;
