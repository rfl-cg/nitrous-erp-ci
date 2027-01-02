-- CD-45 (SEG-77): proteção aplicada pelo dono da plataforma: endereços bloqueados e registro de chaves e prazos. Tabelas da
-- plataforma (sem tenant_id), fechadas ao papel da aplicação, como as da 0270. Nada tem efeito enquanto o dono não grava.
-- +goose Up
SET LOCAL lock_timeout = '10s';
CREATE TABLE plataforma_bloqueios (
  id          uuid PRIMARY KEY,
  rede        cidr NOT NULL,
  descricao   text NOT NULL CHECK (length(descricao) BETWEEN 1 AND 300),
  criado_em   timestamptz NOT NULL,
  criado_por  text NOT NULL,
  expira_em   timestamptz,
  removido_em timestamptz
);
CREATE INDEX plataforma_bloqueios_ativos ON plataforma_bloqueios (criado_em DESC) WHERE removido_em IS NULL;

-- Chaves (certificados, tokens, senhas de serviço) e obrigações que o dono digita, com data e aviso. Nunca o segredo em si.
CREATE TABLE plataforma_prazos (
  id            uuid PRIMARY KEY,
  tipo          text NOT NULL CHECK (tipo IN ('chave', 'obrigacao')),
  titulo        text NOT NULL CHECK (length(titulo) BETWEEN 1 AND 120),
  local         text NOT NULL DEFAULT '' CHECK (length(local) <= 200),
  observacao    text NOT NULL DEFAULT '' CHECK (length(observacao) <= 500),
  vence_em      date NOT NULL,
  dia_base      smallint NOT NULL CHECK (dia_base BETWEEN 1 AND 31),
  repete        text NOT NULL DEFAULT '' CHECK (repete IN ('', 'mensal', 'trimestral', 'anual')),
  aviso_dias    integer NOT NULL DEFAULT 30 CHECK (aviso_dias BETWEEN 0 AND 365),
  criado_em     timestamptz NOT NULL,
  atualizado_em timestamptz NOT NULL,
  concluido_em  timestamptz
);
CREATE INDEX plataforma_prazos_abertos ON plataforma_prazos (tipo, vence_em) WHERE concluido_em IS NULL;

-- +goose StatementBegin
DO $$ DECLARE t text; BEGIN
  FOREACH t IN ARRAY ARRAY['plataforma_bloqueios','plataforma_prazos'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY sys_console ON %I FOR ALL TO nitrous_sys USING (true) WITH CHECK (true)', t);
    EXECUTE format('REVOKE ALL ON %I FROM PUBLIC', t);
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
      EXECUTE format('REVOKE ALL ON %I FROM nitrous_app', t);
    END IF;
  END LOOP;
END $$;
-- +goose StatementEnd
GRANT SELECT, INSERT, UPDATE ON plataforma_bloqueios TO nitrous_sys;
GRANT SELECT, INSERT, UPDATE, DELETE ON plataforma_prazos TO nitrous_sys;

-- +goose Down
DROP TABLE plataforma_prazos, plataforma_bloqueios;
