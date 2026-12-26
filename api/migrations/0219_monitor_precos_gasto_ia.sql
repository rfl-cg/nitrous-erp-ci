-- LX-09: livro do gasto de IA do monitor de preços. Cada leitura que gastou grava uma linha aqui; apagar o envio não apaga o gasto,
-- então o teto diário continua contando o que já foi pago. envio_id não tem FK de propósito (o envio pode ser excluído).
-- +goose Up
CREATE TABLE monitor_gastos_ia (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  envio_id       uuid NOT NULL,
  lido_em        timestamptz NOT NULL DEFAULT now(),
  custo_microusd bigint NOT NULL CHECK (custo_microusd > 0)
);
CREATE INDEX monitor_gastos_ia_dia ON monitor_gastos_ia (tenant_id, lido_em);

ALTER TABLE monitor_gastos_ia ENABLE ROW LEVEL SECURITY;
ALTER TABLE monitor_gastos_ia FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON monitor_gastos_ia USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- o que já foi gasto antes do livro existir
INSERT INTO monitor_gastos_ia (tenant_id, envio_id, lido_em, custo_microusd)
  SELECT tenant_id, id, lido_em, custo_microusd FROM monitor_envios WHERE lido_em IS NOT NULL AND custo_microusd > 0;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE monitor_gastos_ia;
