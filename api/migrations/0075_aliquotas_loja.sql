-- LX-02: alíquotas de imposto por loja, usadas na "Conta da venda" e na "Sobra por pedido".
-- É uma aproximação enquanto o fiscal não está em produção (decisão em PENDENCIAS.md): até 6 linhas por loja, cada uma
-- com percentual de 0 a 60 (a soma fica abaixo de 90, conferida no service). "base" diz sobre o que a alíquota incide:
-- 'preco' = o preço de venda (padrão; Lucro Real entra com a alíquota cheia) ou 'agregado' = só sobre o valor agregado
-- (preço menos custo), para quem quer descontar o crédito das compras.

-- +goose Up
CREATE TABLE loja_aliquotas (
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  loja_id     uuid NOT NULL REFERENCES lojas(id) ON DELETE CASCADE,
  ordem       smallint NOT NULL CHECK (ordem BETWEEN 1 AND 6),
  nome        text NOT NULL CHECK (length(btrim(nome)) BETWEEN 1 AND 40),
  percentual  numeric(5,2) NOT NULL CHECK (percentual >= 0 AND percentual <= 60),
  base        text NOT NULL DEFAULT 'preco' CHECK (base IN ('preco','agregado')),
  PRIMARY KEY (loja_id, ordem)
);
CREATE INDEX ON loja_aliquotas (tenant_id);

ALTER TABLE loja_aliquotas ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON loja_aliquotas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON loja_aliquotas TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE loja_aliquotas;
