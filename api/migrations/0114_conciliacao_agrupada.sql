-- +goose Up
-- OE-14: uma linha do banco que liquida vários lançamentos (a maquininha paga 8 vendas num crédito). A linha continua
-- ligada ao primeiro lançamento (lancamento_id / baixa_id) e `agrupada` avisa que os itens estão em
-- extrato_linha_itens: cada lançamento, a baixa que a conciliação deu nele e quanto dela vem desta linha.
-- O inverso (vários créditos para um lançamento) já funciona com baixas parciais, uma por linha.

ALTER TABLE extrato_linhas ADD COLUMN agrupada boolean NOT NULL DEFAULT false;

CREATE TABLE extrato_linha_itens (
  id            uuid PRIMARY KEY,
  tenant_id     uuid NOT NULL REFERENCES tenants(id),
  linha_id      uuid NOT NULL REFERENCES extrato_linhas(id) ON DELETE CASCADE,
  lancamento_id uuid NOT NULL REFERENCES lancamentos(id),
  baixa_id      uuid NOT NULL REFERENCES lancamento_baixas(id),
  valor         numeric(14,2) NOT NULL CHECK (valor > 0),
  ordem         int NOT NULL DEFAULT 0,
  created_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, baixa_id)
);
CREATE INDEX ON extrato_linha_itens (tenant_id, linha_id, ordem);
CREATE INDEX ON extrato_linha_itens (tenant_id, lancamento_id);

-- +goose StatementBegin
DO $$
BEGIN
  EXECUTE 'ALTER TABLE extrato_linha_itens ENABLE ROW LEVEL SECURITY';
  EXECUTE 'CREATE POLICY tenant_isolation ON extrato_linha_itens USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())';
END $$;
-- +goose StatementEnd

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE extrato_linha_itens CASCADE;
ALTER TABLE extrato_linhas DROP COLUMN agrupada;
