-- X-58: ICMS de antecipação parcial das compras interestaduais para revenda (Lei 7.014/96, art. 12-A, Bahia).
-- Uma linha por compra, com a memória do cálculo; a conta a pagar do mês (origem 'antecipacao_parcial') soma as linhas do mês.
-- +goose Up
CREATE TABLE antecipacoes_parciais (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id          uuid NOT NULL REFERENCES lojas(id),
  compra_id        uuid NOT NULL REFERENCES compras(id) ON DELETE CASCADE,
  competencia      date NOT NULL,                               -- primeiro dia do mês da entrada
  uf_origem        text NOT NULL,
  base             numeric(14,2) NOT NULL,                      -- soma das mercadorias sujeitas (art. 23, III)
  aliquota_interna numeric(7,4) NOT NULL,
  icms_destacado   numeric(14,2) NOT NULL,                      -- crédito do documento de aquisição, deduzido
  apurado          numeric(14,2) NOT NULL,                      -- base × alíquota interna − destacado
  reducao_pct      numeric(5,2) NOT NULL DEFAULT 0,             -- 20% para ME/EPP que paga no prazo
  devido           numeric(14,2) NOT NULL,
  vencimento       date NOT NULL,
  codigo_receita   text NOT NULL DEFAULT '',
  memoria          jsonb NOT NULL DEFAULT '{}',
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, compra_id)
);
CREATE INDEX antecipacoes_parciais_mes_idx ON antecipacoes_parciais (tenant_id, loja_id, competencia);
ALTER TABLE antecipacoes_parciais ENABLE ROW LEVEL SECURITY;
ALTER TABLE antecipacoes_parciais FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON antecipacoes_parciais USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

ALTER TABLE lancamentos DROP CONSTRAINT lancamentos_origem_check;
ALTER TABLE lancamentos ADD CONSTRAINT lancamentos_origem_check
  CHECK (origem IN ('manual','venda','compra','transferencia','conta_fixa','devolucao','nota','devolucao_compra','antecipacao_parcial'));

SELECT app_fk_tenant();

-- +goose Down
UPDATE lancamentos SET origem = 'manual', origem_id = NULL, updated_at = now() WHERE origem = 'antecipacao_parcial';
ALTER TABLE lancamentos DROP CONSTRAINT lancamentos_origem_check;
ALTER TABLE lancamentos ADD CONSTRAINT lancamentos_origem_check
  CHECK (origem IN ('manual','venda','compra','transferencia','conta_fixa','devolucao','nota','devolucao_compra'));
DROP TABLE antecipacoes_parciais;
