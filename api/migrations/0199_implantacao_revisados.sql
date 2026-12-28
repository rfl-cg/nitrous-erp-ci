-- +goose Up
-- YT-09: passos do checklist de implantação que não têm dado próprio para provar que foram feitos (o plano de contas e as
-- formas de pagamento já nascem prontos). A marca é gravada quando a pessoa mexe no cadastro pelo serviço ou toca em «Marcar como revisado».
ALTER TABLE tenant_config ADD COLUMN implantacao_revisados text[] NOT NULL DEFAULT '{}'
  CHECK (implantacao_revisados <@ ARRAY['plano_contas', 'formas_pagamento']::text[]);

-- +goose Down
ALTER TABLE tenant_config DROP COLUMN implantacao_revisados;
