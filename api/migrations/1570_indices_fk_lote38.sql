-- +goose Up
-- Índices (tenant_id, coluna) das FKs compostas que o lote 38 criou sem índice (guarda TestArquiteturaFKCompostaTemIndice).
-- Só nas tabelas que crescem: histórico de e-mails de XML recebidos, conversas e mensagens dos canais.
-- entrada_xml_enderecos (um código por empresa) é cadastro pequeno: a loja_id dela fica em fkSemIndiceExcecoes.
CREATE INDEX IF NOT EXISTS entrada_xml_mensagens_endereco_idx ON entrada_xml_mensagens (tenant_id, endereco_id);
CREATE INDEX IF NOT EXISTS entrada_xml_mensagens_loja_idx ON entrada_xml_mensagens (tenant_id, loja_id);
CREATE INDEX IF NOT EXISTS msg_conversas_pessoa_idx ON msg_conversas (tenant_id, pessoa_id);
CREATE INDEX IF NOT EXISTS msg_conversa_msgs_outbox_idx ON msg_conversa_msgs (tenant_id, outbox_id);

-- +goose Down
DROP INDEX IF EXISTS msg_conversa_msgs_outbox_idx;
DROP INDEX IF EXISTS msg_conversas_pessoa_idx;
DROP INDEX IF EXISTS entrada_xml_mensagens_loja_idx;
DROP INDEX IF EXISTS entrada_xml_mensagens_endereco_idx;
