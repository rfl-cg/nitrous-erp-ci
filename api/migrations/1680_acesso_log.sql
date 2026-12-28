-- +goose Up
-- PERM-27 (Permissões v2, docs/modulos/permissoes-v2.md §20): a trilha de acesso. O número é 1680 (a especificação diz 0624; a faixa
-- do pacote auditoria é 1680-1689). Nada muda para quem não liga a leitura: a tabela só ganha linha de quem a escreve.
--
-- Decisões:
--  * As partições mensais moram no esquema acesso_particoes, fora do public: as varreduras do catálogo (RLS, uuid sem FK, bytea) olham
--    o public e não precisam conhecer partições que nascem todo mês. O nitrous_app não tem privilégio nelas; só enxerga o pai.
--  * Uma partição DEFAULT recebe qualquer linha sem partição: faltar a partição do mês nunca derruba a requisição de ninguém.
--  * A cadeia de hash é por empresa e a ordem é a coluna seq. A cabeça da cadeia (acesso_log_cabeca) é travada por linha, só da empresa:
--    empresas diferentes nunca esperam umas pelas outras. A cabeça também sobrevive ao expurgo das partições.
--  * Só inserção: o nitrous_app não tem UPDATE, DELETE nem TRUNCATE e uma trigger recusa até o superusuário.
CREATE SCHEMA IF NOT EXISTS acesso_particoes;

CREATE TABLE acesso_log (
  id           uuid        NOT NULL,
  tenant_id    uuid        NOT NULL,
  seq          bigint      NOT NULL,
  criado_em    timestamptz NOT NULL,
  ator_tipo    text        NOT NULL,
  ator_id      uuid,
  usuario_id   uuid,       -- a pessoa real (o criador da chave, se for agente); sem FK de propósito: a trilha sobrevive à pessoa (LGPD)
  canal        text        NOT NULL,
  app          text,
  aparelho_id  uuid,
  ip_mascarado text,
  evento       text        NOT NULL,
  dominio      text,
  entidade_id  uuid,
  quantidade   int,
  classes      text[],
  filtros_hash bytea,
  decisao_id   uuid,
  motivo       text,       -- só código (a regra do pacote acessolog); texto livre nunca entra
  emergencia   boolean     NOT NULL DEFAULT false,
  hash_anterior bytea      NOT NULL,
  hash         bytea       NOT NULL,
  PRIMARY KEY (tenant_id, criado_em, id)
) PARTITION BY RANGE (criado_em);
CREATE INDEX acesso_log_seq ON acesso_log (tenant_id, seq);
CREATE INDEX acesso_log_usuario ON acesso_log (tenant_id, usuario_id, criado_em DESC) WHERE usuario_id IS NOT NULL;
CREATE INDEX acesso_log_evento ON acesso_log (tenant_id, evento, criado_em DESC);

CREATE TABLE acesso_particoes.log_padrao PARTITION OF acesso_log DEFAULT;

-- +goose StatementBegin
CREATE FUNCTION acesso_log_recusa() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'a trilha de acesso só aceita inserção' USING ERRCODE = '42501';
END $$;
-- +goose StatementEnd
CREATE TRIGGER acesso_log_somente_insercao BEFORE UPDATE OR DELETE ON acesso_log
  FOR EACH ROW EXECUTE FUNCTION acesso_log_recusa();

ALTER TABLE acesso_log ENABLE ROW LEVEL SECURITY;
ALTER TABLE acesso_log FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON acesso_log USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
REVOKE ALL ON acesso_log FROM nitrous_app;
GRANT SELECT, INSERT ON acesso_log TO nitrous_app;
-- A rotina de âncoras (nitrous_sys, sem empresa) lê só o que a cadeia usa.
GRANT SELECT (tenant_id, seq, criado_em, hash) ON acesso_log TO nitrous_sys;
CREATE POLICY sys_ler ON acesso_log FOR SELECT TO nitrous_sys USING (true);

-- A cabeça da cadeia: o último elo de cada empresa. Quem escreve trava a linha da própria empresa.
CREATE TABLE acesso_log_cabeca (
  tenant_id     uuid        PRIMARY KEY DEFAULT app_tenant() REFERENCES tenants(id),
  seq           bigint      NOT NULL,
  hash          bytea       NOT NULL,
  criado_em     timestamptz NOT NULL,
  atualizado_em timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE acesso_log_cabeca ENABLE ROW LEVEL SECURITY;
ALTER TABLE acesso_log_cabeca FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON acesso_log_cabeca USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE ON acesso_log_cabeca TO nitrous_app;

-- Âncoras diárias: o último hash e a quantidade do dia (Brasília). Guardam a cadeia verificável depois que a partição velha cai.
CREATE TABLE acesso_log_ancoras (
  tenant_id   uuid        NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  dia         date        NOT NULL,
  ultimo_seq  bigint      NOT NULL,
  ultimo_hash bytea       NOT NULL,
  quantidade  bigint      NOT NULL,
  criada_em   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, dia)
);
ALTER TABLE acesso_log_ancoras ENABLE ROW LEVEL SECURITY;
ALTER TABLE acesso_log_ancoras FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON acesso_log_ancoras USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT ON acesso_log_ancoras TO nitrous_app;
GRANT SELECT, INSERT ON acesso_log_ancoras TO nitrous_sys;
CREATE POLICY sys_ler ON acesso_log_ancoras FOR SELECT TO nitrous_sys USING (true);
CREATE POLICY sys_inserir ON acesso_log_ancoras FOR INSERT TO nitrous_sys WITH CHECK (true);
CREATE TRIGGER acesso_log_ancoras_somente_insercao BEFORE UPDATE OR DELETE ON acesso_log_ancoras
  FOR EACH ROW EXECUTE FUNCTION acesso_log_recusa();

-- Retenção por empresa: de 6 a 60 meses (sem linha vale 12). O expurgo só roda se a plataforma o ligar (NITROUS_ACESSO_LOG_EXPURGO_HORAS).
CREATE TABLE acesso_log_config (
  tenant_id      uuid        PRIMARY KEY DEFAULT app_tenant() REFERENCES tenants(id),
  retencao_meses int         NOT NULL CHECK (retencao_meses BETWEEN 6 AND 60),
  atualizado_em  timestamptz NOT NULL DEFAULT now(),
  atualizado_por uuid        -- sem FK de propósito (como acesso_config): a pessoa pode ser excluída depois
);
ALTER TABLE acesso_log_config ENABLE ROW LEVEL SECURITY;
ALTER TABLE acesso_log_config FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON acesso_log_config USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE ON acesso_log_config TO nitrous_app;
GRANT SELECT (tenant_id, retencao_meses) ON acesso_log_config TO nitrous_sys;
CREATE POLICY sys_ler ON acesso_log_config FOR SELECT TO nitrous_sys USING (true);

-- Partições: a função cria a do mês (limites à meia-noite de Brasília). Roda só como nitrous_sys, com o dono da tabela. Se a DEFAULT já
-- guarda linhas do mês (a rotina atrasou), não cria e avisa: as linhas continuam na DEFAULT, verificáveis, e a métrica de partição
-- faltando acende.
-- +goose StatementBegin
CREATE FUNCTION acesso_log_garantir_particao(p_mes date) RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public SET lock_timeout = '3s' AS $$
DECLARE
  mes  date := date_trunc('month', p_mes)::date;
  nome text := 'log_' || to_char(date_trunc('month', p_mes)::date, 'YYYYMM');
  ini  timestamptz := mes::timestamp AT TIME ZONE 'America/Sao_Paulo';
  fim  timestamptz := (mes + interval '1 month')::timestamp AT TIME ZONE 'America/Sao_Paulo';
BEGIN
  IF mes < (now() - interval '5 years')::date OR mes > (now() + interval '1 year')::date THEN
    RAISE EXCEPTION 'mês fora da janela das partições da trilha de acesso';
  END IF;
  IF to_regclass('acesso_particoes.' || nome) IS NOT NULL THEN
    RETURN nome;
  END IF;
  EXECUTE format('CREATE TABLE acesso_particoes.%I PARTITION OF public.acesso_log FOR VALUES FROM (%L) TO (%L)', nome, ini, fim);
  RETURN nome;
EXCEPTION
  WHEN duplicate_table THEN RETURN nome;
  WHEN lock_not_available OR check_violation THEN
    RAISE WARNING 'partição % da trilha de acesso não criada agora: %', nome, SQLERRM;
    RETURN NULL;
END $$;
-- +goose StatementEnd

-- Expurgo: derruba uma partição inteira e nunca uma de menos de 6 meses completos (o piso vale mesmo que a rotina erre).
-- +goose StatementBegin
CREATE FUNCTION acesso_log_descartar_particao(p_nome text) RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public SET lock_timeout = '10s' AS $$
DECLARE
  fim timestamptz;
BEGIN
  IF p_nome !~ '^log_[0-9]{6}$' THEN
    RAISE EXCEPTION 'partição inválida da trilha de acesso';
  END IF;
  fim := ((to_date(substr(p_nome, 5, 6), 'YYYYMM') + interval '1 month')::timestamp AT TIME ZONE 'America/Sao_Paulo');
  IF fim > now() - interval '6 months' THEN
    RAISE EXCEPTION 'a trilha de acesso guarda no mínimo 6 meses';
  END IF;
  IF to_regclass('acesso_particoes.' || p_nome) IS NULL THEN
    RETURN false;
  END IF;
  EXECUTE format('ALTER TABLE public.acesso_log DETACH PARTITION acesso_particoes.%I', p_nome);
  EXECUTE format('DROP TABLE acesso_particoes.%I', p_nome);
  RETURN true;
END $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION acesso_log_garantir_particao(date) FROM PUBLIC;
REVOKE ALL ON FUNCTION acesso_log_descartar_particao(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION acesso_log_garantir_particao(date) TO nitrous_sys;
GRANT EXECUTE ON FUNCTION acesso_log_descartar_particao(text) TO nitrous_sys;

-- O mês passado, o atual e os três seguintes já nascem prontos.
SELECT acesso_log_garantir_particao((date_trunc('month', now() AT TIME ZONE 'America/Sao_Paulo') + make_interval(months => i))::date)
  FROM generate_series(-1, 3) AS i;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE acesso_log_config;
DROP TABLE acesso_log_ancoras;
DROP TABLE acesso_log_cabeca;
DROP TABLE acesso_log;
DROP FUNCTION acesso_log_garantir_particao(date);
DROP FUNCTION acesso_log_descartar_particao(text);
DROP FUNCTION acesso_log_recusa();
DROP SCHEMA acesso_particoes CASCADE;
