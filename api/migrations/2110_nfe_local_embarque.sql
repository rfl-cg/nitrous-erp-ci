-- telas-56: «Informar local de embarque» (grupo exporta da NF-e). A chave nasce desligada (só o administrador liga) e a coluna da
-- nota é anulável: o código antigo não lê nenhuma das duas, então a volta de versão (rollback) segue funcionando.
-- +goose Up
SET LOCAL lock_timeout = '10s';

ALTER TABLE tenant_config ADD COLUMN IF NOT EXISTS nfe_local_embarque boolean NOT NULL DEFAULT false;
ALTER TABLE notas_fiscais ADD COLUMN IF NOT EXISTS exportacao jsonb;

-- +goose Down
ALTER TABLE notas_fiscais DROP COLUMN IF EXISTS exportacao;
ALTER TABLE tenant_config DROP COLUMN IF EXISTS nfe_local_embarque;
