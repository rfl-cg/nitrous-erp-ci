-- financeiro-55: «Ratear» e «Data de competência» na conta fixa; plano de contas por parcela de venda.
-- O rateio do modelo fica numa tabela própria; cada fatura gerada ganha a sua cópia em lancamento_rateios.
-- competencia_indice vazio (o padrão, e todas as contas de hoje) = cada fatura tem a competência do próprio vencimento.
-- Preenchido = contas_fixas.competencia é a competência da fatura de número competencia_indice (contado de zero) e as
-- outras andam pela mesma recorrência. A versão anterior da aplicação não lê a coluna nem a tabela nova.
-- +goose Up
ALTER TABLE contas_fixas ADD COLUMN IF NOT EXISTS competencia_indice int CHECK (competencia_indice >= 0);

CREATE TABLE conta_fixa_rateios (
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  conta_fixa_id    uuid NOT NULL REFERENCES contas_fixas(id) ON DELETE CASCADE,
  ordem            int NOT NULL,
  plano_conta_id   uuid NOT NULL REFERENCES plano_contas(id),
  centro_custo_id  uuid REFERENCES centros_custo(id),
  percentual       numeric(8,4) NOT NULL CHECK (percentual > 0 AND percentual <= 100),
  PRIMARY KEY (conta_fixa_id, ordem)
);
ALTER TABLE conta_fixa_rateios ENABLE ROW LEVEL SECURITY;
ALTER TABLE conta_fixa_rateios FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON conta_fixa_rateios USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
CREATE INDEX ON conta_fixa_rateios (tenant_id, conta_fixa_id);
CREATE INDEX ON conta_fixa_rateios (tenant_id, plano_conta_id);
CREATE INDEX ON conta_fixa_rateios (tenant_id, centro_custo_id);

-- Plano de contas por parcela de venda (referência 04 §2.2). Vazio (o padrão, e tudo o que já existe) = «Vendas de produtos».
ALTER TABLE pedido_parcelas ADD COLUMN IF NOT EXISTS plano_conta_id uuid REFERENCES plano_contas(id);
CREATE INDEX IF NOT EXISTS pedido_parcelas_plano_conta_idx ON pedido_parcelas (tenant_id, plano_conta_id) WHERE plano_conta_id IS NOT NULL;

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE pedido_parcelas DROP COLUMN IF EXISTS plano_conta_id;
DROP TABLE IF EXISTS conta_fixa_rateios;
ALTER TABLE contas_fixas DROP COLUMN IF EXISTS competencia_indice;
