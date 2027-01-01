-- +goose Up
ALTER TABLE email_supressoes DROP CONSTRAINT email_supressoes_motivo_check;
ALTER TABLE email_supressoes ADD CONSTRAINT email_supressoes_motivo_check
    CHECK (motivo IN ('hard_bounce', 'spam', 'unsubscribed', 'blocked', 'invalid_email'));
GRANT SELECT (motivo), UPDATE (motivo) ON email_supressoes TO nitrous_sys;
CREATE POLICY sys_email_supressoes_update ON email_supressoes FOR UPDATE TO nitrous_sys
    USING (true) WITH CHECK (motivo <> 'unsubscribed');

-- +goose Down
DROP POLICY sys_email_supressoes_update ON email_supressoes;
REVOKE SELECT (motivo), UPDATE (motivo) ON email_supressoes FROM nitrous_sys;
UPDATE email_supressoes SET motivo = 'hard_bounce' WHERE motivo IN ('blocked', 'invalid_email');
ALTER TABLE email_supressoes DROP CONSTRAINT email_supressoes_motivo_check;
ALTER TABLE email_supressoes ADD CONSTRAINT email_supressoes_motivo_check
    CHECK (motivo IN ('hard_bounce', 'spam', 'unsubscribed'));
