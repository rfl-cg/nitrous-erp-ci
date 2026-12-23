-- CRM-G14 (Outlook): o MESMO motor de sincronia do CON-08 (vínculo da pessoa + mapa de eventos + rotina) passa a servir também o calendário
-- do Outlook (Microsoft Graph). Só falta dizer de que provedor é cada vínculo; as tabelas e as policies seguem as mesmas (o nome «google_*»
-- ficou para não mudar o que já existe). Uma pessoa tem UM vínculo (UNIQUE tenant_id, user_id): liga o Google OU o Outlook.
-- +goose Up
ALTER TABLE google_vinculos ADD COLUMN provedor text NOT NULL DEFAULT 'google' CHECK (provedor IN ('google', 'microsoft'));

-- +goose Down
ALTER TABLE google_vinculos DROP COLUMN provedor;
