-- CD-23: histórico das versões publicadas (console do dono). Tabela da PLATAFORMA, sem tenant_id de propósito (como as da migration
-- 0270): só o nitrous_sys lê e grava. A API registra a própria versão a cada subida; reinício não duplica (versão é a chave).
-- +goose Up

CREATE TABLE plataforma_publicacoes (
  versao          text PRIMARY KEY CHECK (char_length(versao) BETWEEN 1 AND 100), -- SHA da imagem no ar
  migration       text NOT NULL DEFAULT '',
  primeira_subida timestamptz NOT NULL DEFAULT now(),
  ambiente        text NOT NULL DEFAULT ''
);
CREATE INDEX plataforma_publicacoes_subida ON plataforma_publicacoes (primeira_subida DESC, versao DESC);

ALTER TABLE plataforma_publicacoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE plataforma_publicacoes FORCE ROW LEVEL SECURITY;
CREATE POLICY sys_console ON plataforma_publicacoes FOR ALL TO nitrous_sys USING (true) WITH CHECK (true);
REVOKE ALL ON plataforma_publicacoes FROM PUBLIC;
-- +goose StatementBegin
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    REVOKE ALL ON plataforma_publicacoes FROM nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd
GRANT SELECT, INSERT ON plataforma_publicacoes TO nitrous_sys;

-- +goose Down
DROP TABLE plataforma_publicacoes;
