-- +goose Up
-- console-55: passkey (WebAuthn) do console do dono. Tabelas da plataforma (sem tenant_id, como as da 0270): só o nitrous_sys acessa.
-- A passkey é um segundo caminho de entrada: o aplicativo autenticador e os códigos de recuperação continuam valendo.
CREATE TABLE plataforma_passkeys (
  id            uuid PRIMARY KEY,
  user_id       uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  credencial_id bytea NOT NULL UNIQUE,
  nome          text NOT NULL,
  -- webauthn.Credential da biblioteca: chave pública, contador, bandeiras (nada aqui é segredo)
  credencial    jsonb NOT NULL,
  criada_em     timestamptz NOT NULL DEFAULT now(),
  usada_em      timestamptz,
  -- a senha (sha256 do hash guardado) e a ativação das duas etapas de quando foi registrada: mudou qualquer uma, a passkey é revogada
  vinculo_senha   bytea NOT NULL,
  vinculo_2fa     timestamptz NOT NULL,
  revogada_em     timestamptz,
  revogada_motivo text CHECK (revogada_motivo IN ('senha', 'duas-etapas'))
);
CREATE INDEX plataforma_passkeys_usuario ON plataforma_passkeys (user_id);

-- Desafios de uso único (registro e entrada): a conclusão apaga a linha antes de conferir a assinatura.
CREATE TABLE plataforma_passkey_desafios (
  id        uuid PRIMARY KEY,
  tipo      text NOT NULL CHECK (tipo IN ('registro', 'entrada')),
  user_id   uuid REFERENCES users(id) ON DELETE CASCADE,
  dados     jsonb NOT NULL,
  expira_em timestamptz NOT NULL
);
CREATE INDEX plataforma_passkey_desafios_expira ON plataforma_passkey_desafios (expira_em);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['plataforma_passkeys', 'plataforma_passkey_desafios'] LOOP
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
GRANT SELECT, INSERT, UPDATE, DELETE ON plataforma_passkeys TO nitrous_sys;
GRANT SELECT, INSERT, DELETE ON plataforma_passkey_desafios TO nitrous_sys;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE plataforma_passkey_desafios, plataforma_passkeys;
