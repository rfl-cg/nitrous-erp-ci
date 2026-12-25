-- +goose Up
ALTER TABLE acesso_config ADD COLUMN ia_expurgo boolean NOT NULL DEFAULT false;
ALTER TABLE ia_conversas ADD COLUMN ultima_mensagem_em timestamptz;
UPDATE ia_conversas c SET ultima_mensagem_em=coalesce((SELECT max(created_at) FROM ia_mensagens WHERE tenant_id=c.tenant_id AND conversa_id=c.id),c.created_at);
ALTER TABLE ia_conversas ALTER COLUMN ultima_mensagem_em SET NOT NULL, ALTER COLUMN ultima_mensagem_em SET DEFAULT now();
CREATE INDEX ia_conversas_recentes ON ia_conversas(tenant_id,usuario_id,ultima_mensagem_em DESC);
-- +goose StatementBegin
CREATE FUNCTION app_ia_ultima_mensagem() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 UPDATE ia_conversas SET ultima_mensagem_em=greatest(ultima_mensagem_em,NEW.created_at) WHERE tenant_id=NEW.tenant_id AND id=NEW.conversa_id;
 RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER ia_ultima_mensagem AFTER INSERT ON ia_mensagens FOR EACH ROW EXECUTE FUNCTION app_ia_ultima_mensagem();
-- +goose Down
DROP TRIGGER ia_ultima_mensagem ON ia_mensagens;
DROP FUNCTION app_ia_ultima_mensagem();
ALTER TABLE ia_conversas DROP COLUMN ultima_mensagem_em;
ALTER TABLE acesso_config DROP COLUMN ia_expurgo;
