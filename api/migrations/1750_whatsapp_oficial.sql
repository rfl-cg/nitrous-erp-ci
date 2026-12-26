-- WhatsApp OFICIAL (Meta, Cloud API) como segundo transporte do WhatsApp, ao lado da Evolution (QR). Não cria tabela: usa o canal
-- (msg_canais), a fila (msg_outbox) e a conexão da Central (integracoes_conexoes), onde as credenciais ficam cifradas.
--
-- 1. provedor «meta_cloud» no canal de mensagens (a empresa escolhe; o padrão continua o que já era);
-- 2. categoria de cobrança (service, utility, marketing, authentication) e dados do modelo em cada mensagem da fila, para a visão de
--    Uso mostrar o custo depois;
-- 3. o webhook é público: acha a empresa pelo phone_number_id, que é o ext_conta_id da conexão. O papel entre empresas (nitrous_sys) lê
--    só 5 colunas da conexão do WhatsApp oficial (nunca credencial, cifrada ou não) e a conexão ativa é única no sistema inteiro.
-- +goose Up
ALTER TABLE msg_canais DROP CONSTRAINT msg_canais_provedor_check;
ALTER TABLE msg_canais ADD CONSTRAINT msg_canais_provedor_check CHECK (provedor IN ('fake', 'whatsmeow', 'telegram_bot', 'evolution', 'meta_cloud'));

ALTER TABLE msg_outbox
  ADD COLUMN categoria     text CHECK (categoria IN ('service', 'utility', 'marketing', 'authentication')), -- vazio: o provedor não cobra por categoria (Evolution)
  ADD COLUMN modelo_nome   text NOT NULL DEFAULT '',   -- modelo aprovado da Meta (vazio: texto livre ou documento)
  ADD COLUMN modelo_idioma text NOT NULL DEFAULT '',
  ADD COLUMN modelo_vars   jsonb;                      -- variáveis do corpo, na ordem ({{1}}, {{2}}…)
CREATE INDEX msg_outbox_categoria_idx ON msg_outbox (tenant_id, categoria, criado_em DESC) WHERE categoria IS NOT NULL;

GRANT SELECT (id, tenant_id, provedor, ext_conta_id, estado) ON integracoes_conexoes TO nitrous_sys;
CREATE POLICY sys_whatsapp_oficial ON integracoes_conexoes FOR SELECT TO nitrous_sys USING (provedor = 'whatsapp_oficial');
CREATE UNIQUE INDEX integracoes_conexoes_whatsapp_oficial_uq ON integracoes_conexoes (ext_conta_id)
  WHERE provedor = 'whatsapp_oficial' AND estado <> 'desconectada' AND ext_conta_id <> '';

-- +goose Down
DROP INDEX integracoes_conexoes_whatsapp_oficial_uq;
DROP POLICY sys_whatsapp_oficial ON integracoes_conexoes;
REVOKE SELECT (id, tenant_id, provedor, ext_conta_id, estado) ON integracoes_conexoes FROM nitrous_sys;
DROP INDEX msg_outbox_categoria_idx;
ALTER TABLE msg_outbox DROP COLUMN modelo_vars, DROP COLUMN modelo_idioma, DROP COLUMN modelo_nome, DROP COLUMN categoria;
ALTER TABLE msg_canais DROP CONSTRAINT msg_canais_provedor_check;
ALTER TABLE msg_canais ADD CONSTRAINT msg_canais_provedor_check CHECK (provedor IN ('fake', 'whatsmeow', 'telegram_bot', 'evolution'));
