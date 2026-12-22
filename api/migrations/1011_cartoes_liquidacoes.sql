-- CON-01c: o EEFI da Rede diz «a parcela N do RV X foi paga em tal dia» e pode chegar antes das vendas (EEVC). A liquidação fica guardada
-- por resumo (grupo) e parcela e é aplicada nas parcelas na ordem em que chegarem, venda primeiro ou pagamento primeiro.
-- +goose Up
CREATE TABLE cartao_liquidacoes (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id         uuid NOT NULL REFERENCES lojas(id),
  adquirente      text NOT NULL,
  grupo           text NOT NULL,
  numero          int NOT NULL CHECK (numero >= 1),
  data            date NOT NULL,
  pagamento_chave text NOT NULL DEFAULT '',
  antecipada      boolean NOT NULL DEFAULT false,
  arquivo_id      uuid REFERENCES cartao_arquivos(id) ON DELETE SET NULL,
  created_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, adquirente, grupo, numero)
);
ALTER TABLE cartao_liquidacoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE cartao_liquidacoes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON cartao_liquidacoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON cartao_liquidacoes TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE cartao_liquidacoes;
