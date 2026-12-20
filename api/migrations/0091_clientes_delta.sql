-- +goose Up
-- Delta de clientes para o cache do Modo vendedor (VC-08): todo UPDATE de pessoa (inclusive exclusão lógica, inativar em massa
-- e troca de vendedor) marca a mudança, para o delta enxergar quem saiu da carteira. Mesma função da 0088.
CREATE TRIGGER pessoas_updated_at BEFORE UPDATE ON pessoas FOR EACH ROW EXECUTE FUNCTION app_toca_updated_at();
CREATE INDEX pessoas_updated_idx ON pessoas (tenant_id, updated_at) WHERE papel = 'cliente';

-- +goose Down
DROP INDEX pessoas_updated_idx;
DROP TRIGGER pessoas_updated_at ON pessoas;
