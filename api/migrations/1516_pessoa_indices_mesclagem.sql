-- CAD-01 (revisão): índices nas colunas que apontam para pessoas e ainda não tinham um. A mesclagem faz UPDATE e count por
-- (tenant_id, coluna) em cada uma; sem índice, cada passo varre a tabela inteira. As demais colunas do mapa já ganharam o índice na 1415.
-- +goose Up
CREATE INDEX IF NOT EXISTS contas_fixas_pessoa_id_mescla_idx ON contas_fixas (tenant_id, pessoa_id);
CREATE INDEX IF NOT EXISTS conciliacao_regras_pessoa_id_mescla_idx ON conciliacao_regras (tenant_id, pessoa_id);
CREATE INDEX IF NOT EXISTS rotas_visita_paradas_pessoa_id_mescla_idx ON rotas_visita_paradas (tenant_id, pessoa_id);
CREATE INDEX IF NOT EXISTS mk_bloqueios_cliente_id_mescla_idx ON mk_bloqueios (tenant_id, cliente_id);
CREATE INDEX IF NOT EXISTS tabela_preco_regras_cliente_id_mescla_idx ON tabela_preco_regras (tenant_id, cliente_id);
CREATE INDEX IF NOT EXISTS msg_conversas_pessoa_id_mescla_idx ON msg_conversas (tenant_id, pessoa_id);

-- +goose Down
DROP INDEX IF EXISTS contas_fixas_pessoa_id_mescla_idx;
DROP INDEX IF EXISTS conciliacao_regras_pessoa_id_mescla_idx;
DROP INDEX IF EXISTS rotas_visita_paradas_pessoa_id_mescla_idx;
DROP INDEX IF EXISTS mk_bloqueios_cliente_id_mescla_idx;
DROP INDEX IF EXISTS tabela_preco_regras_cliente_id_mescla_idx;
DROP INDEX IF EXISTS msg_conversas_pessoa_id_mescla_idx;
