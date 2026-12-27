-- +goose Up
-- O id acompanha a aprovação mesmo depois do expurgo da chave de idempotência.
ALTER TABLE aprovacoes ADD COLUMN offline_id uuid;
CREATE UNIQUE INDEX aprovacoes_campo_pedido ON aprovacoes(tenant_id,solicitante_usuario_id,loja_id,offline_id)
 WHERE offline_id IS NOT NULL AND escalada_de IS NULL;
-- A rotina e a exclusão de cadastros não devem varrer a empresa inteira.
CREATE INDEX aprovacoes_beneficiario ON aprovacoes(tenant_id,beneficiario_id);
CREATE INDEX aprovacoes_escalada_de ON aprovacoes(tenant_id,escalada_de);
CREATE INDEX aprovacoes_gerente ON aprovacoes(tenant_id,gerente_id);
CREATE INDEX aprovacao_votos_usuario ON aprovacao_votos(tenant_id,usuario_id);
CREATE INDEX aprovacao_substitutos_usuario ON aprovacao_substitutos(tenant_id,usuario_id);
CREATE INDEX aprovacao_substitutos_criador ON aprovacao_substitutos(tenant_id,criado_por);
CREATE INDEX aprovacao_links_usuario ON aprovacao_links(tenant_id,usuario_id);
-- +goose Down
DROP INDEX aprovacao_links_usuario,aprovacao_substitutos_criador,aprovacao_substitutos_usuario,
 aprovacao_votos_usuario,aprovacoes_gerente,aprovacoes_escalada_de,aprovacoes_beneficiario;
ALTER TABLE aprovacoes DROP COLUMN offline_id;
