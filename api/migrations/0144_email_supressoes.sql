-- +goose Up
CREATE TABLE email_supressoes (
    destinatario_hash bytea PRIMARY KEY CHECK (octet_length(destinatario_hash) = 32),
    motivo text NOT NULL CHECK (motivo IN ('hard_bounce', 'spam', 'unsubscribed')),
    criado_em timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE email_supressoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE email_supressoes FORCE ROW LEVEL SECURITY;
REVOKE ALL ON email_supressoes FROM nitrous_app;
GRANT SELECT (destinatario_hash), INSERT (destinatario_hash, motivo) ON email_supressoes TO nitrous_sys;
CREATE POLICY sys_email_supressoes_select ON email_supressoes FOR SELECT TO nitrous_sys USING (true);
CREATE POLICY sys_email_supressoes_insert ON email_supressoes FOR INSERT TO nitrous_sys WITH CHECK (true);

-- +goose Down
DROP TABLE email_supressoes;
