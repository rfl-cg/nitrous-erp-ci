-- ANOM-01: as regras de aprovação leem, a cada 15 minutos, só as decisões recentes. Sem estes índices a leitura percorre todo o histórico.

-- +goose Up
CREATE INDEX aprovacao_votos_quando_idx ON aprovacao_votos (tenant_id, criado_em);
CREATE INDEX aprovacoes_decididas_idx ON aprovacoes (tenant_id, decidida_em) WHERE decisor_id IS NOT NULL;

-- +goose Down
DROP INDEX aprovacoes_decididas_idx;
DROP INDEX aprovacao_votos_quando_idx;
