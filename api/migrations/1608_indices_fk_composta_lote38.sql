-- +goose NO TRANSACTION
-- +goose Up
-- Lote 40 (correção do lote 38): índice (tenant_id, coluna) para as FKs compostas das tabelas que CRESCEM e nasceram nas tarefas do
-- lote 38 (boletos por e-mail, CRM, MDF-e, decisões da IA de mensagens). Mesmo critério da 1415 e da guarda
-- TestArquiteturaFKCompostaTemIndice. A configuração da IA por loja (ia_atendimento_config) tem uma linha por loja: fica como exceção na guarda.
-- CONCURRENTLY, fora de transação (como a 1529): as escritas não esperam a montagem. Se uma montagem for interrompida, o índice fica
-- INVÁLIDO e o IF NOT EXISTS o pularia: apague-o (DROP INDEX <nome>) e rode a migration de novo.
CREATE INDEX CONCURRENTLY IF NOT EXISTS boleto_envios_lancamento_id_fk_idx ON boleto_envios (tenant_id, lancamento_id);
CREATE INDEX CONCURRENTLY IF NOT EXISTS boleto_envios_loja_id_fk_idx ON boleto_envios (tenant_id, loja_id);
CREATE INDEX CONCURRENTLY IF NOT EXISTS crm_oportunidades_pessoa_id_fk_idx ON crm_oportunidades (tenant_id, pessoa_id);
CREATE INDEX CONCURRENTLY IF NOT EXISTS crm_oportunidades_vendedor_id_fk_idx ON crm_oportunidades (tenant_id, vendedor_id);
CREATE INDEX CONCURRENTLY IF NOT EXISTS mdfe_documentos_veiculo_id_fk_idx ON mdfe_documentos (tenant_id, veiculo_id);
CREATE INDEX CONCURRENTLY IF NOT EXISTS mdfe_documentos_funcionario_id_fk_idx ON mdfe_documentos (tenant_id, funcionario_id);
CREATE INDEX CONCURRENTLY IF NOT EXISTS msg_ia_decisoes_outbox_id_fk_idx ON msg_ia_decisoes (tenant_id, outbox_id);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS msg_ia_decisoes_outbox_id_fk_idx;
DROP INDEX CONCURRENTLY IF EXISTS mdfe_documentos_funcionario_id_fk_idx;
DROP INDEX CONCURRENTLY IF EXISTS mdfe_documentos_veiculo_id_fk_idx;
DROP INDEX CONCURRENTLY IF EXISTS crm_oportunidades_vendedor_id_fk_idx;
DROP INDEX CONCURRENTLY IF EXISTS crm_oportunidades_pessoa_id_fk_idx;
DROP INDEX CONCURRENTLY IF EXISTS boleto_envios_loja_id_fk_idx;
DROP INDEX CONCURRENTLY IF EXISTS boleto_envios_lancamento_id_fk_idx;
