-- +goose Up
-- FIN-10: adiantamento a fornecedor. O pagamento antecipado sai UMA vez da conta (um lançamento a pagar de origem «adiantamento», já
-- quitado, pela mesma baixa do financeiro) e vira crédito do fornecedor (`saldo`). Ao baixar uma conta a pagar do mesmo fornecedor, o
-- crédito abate o saldo da conta por uma baixa «sem caixa»: reduz o que se deve, mas não gera segunda saída de dinheiro.
-- Mesmo desenho do vale-compra (saldo + movimentos), só que do lado do pagar.
CREATE TABLE adiantamentos_fornecedor (
  id             uuid PRIMARY KEY,
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id        uuid NOT NULL REFERENCES lojas(id),
  fornecedor_id  uuid NOT NULL REFERENCES pessoas(id),
  conta_id       uuid NOT NULL REFERENCES contas_bancarias(id),
  lancamento_id  uuid NOT NULL REFERENCES lancamentos(id),
  data           date NOT NULL,
  valor          numeric(14,2) NOT NULL CHECK (valor > 0),
  saldo          numeric(14,2) NOT NULL,
  observacao     text,
  ator_nome      text,
  created_by     uuid,
  created_at     timestamptz NOT NULL DEFAULT clock_timestamp(),
  estornado_em   timestamptz,
  estornado_por  text,
  CONSTRAINT adiantamento_saldo_ck CHECK (saldo >= 0 AND saldo <= valor)
);
CREATE INDEX adiantamentos_fornecedor_idx ON adiantamentos_fornecedor (tenant_id, fornecedor_id, data, id) WHERE estornado_em IS NULL;
CREATE UNIQUE INDEX adiantamentos_lancamento_uq ON adiantamentos_fornecedor (lancamento_id);
ALTER TABLE adiantamentos_fornecedor ENABLE ROW LEVEL SECURITY;
ALTER TABLE adiantamentos_fornecedor FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON adiantamentos_fornecedor USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

CREATE TABLE adiantamento_abatimentos (
  id              uuid PRIMARY KEY,
  tenant_id       uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  adiantamento_id uuid NOT NULL REFERENCES adiantamentos_fornecedor(id),
  lancamento_id   uuid NOT NULL REFERENCES lancamentos(id),
  baixa_id        uuid NOT NULL REFERENCES lancamento_baixas(id),
  valor           numeric(14,2) NOT NULL CHECK (valor > 0),
  ator_nome       text,
  created_at      timestamptz NOT NULL DEFAULT clock_timestamp(),
  estornado_em    timestamptz
);
CREATE INDEX adiantamento_abatimentos_adiant_idx ON adiantamento_abatimentos (tenant_id, adiantamento_id);
CREATE UNIQUE INDEX adiantamento_abatimentos_baixa_uq ON adiantamento_abatimentos (baixa_id, adiantamento_id);
ALTER TABLE adiantamento_abatimentos ENABLE ROW LEVEL SECURITY;
ALTER TABLE adiantamento_abatimentos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON adiantamento_abatimentos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- Baixa que quita parte da conta sem mover dinheiro (abatimento de adiantamento): não entra no saldo de nenhuma conta bancária.
ALTER TABLE lancamento_baixas ADD COLUMN sem_caixa boolean NOT NULL DEFAULT false;

-- A saída de dinheiro do adiantamento é um lançamento a pagar de origem «adiantamento».
ALTER TABLE lancamentos DROP CONSTRAINT lancamentos_origem_check;
ALTER TABLE lancamentos ADD CONSTRAINT lancamentos_origem_check
  CHECK (origem IN ('manual','venda','compra','transferencia','conta_fixa','devolucao','nota','devolucao_compra','antecipacao_parcial','adiantamento'));

SELECT app_fk_tenant();

-- +goose Down
DELETE FROM adiantamento_abatimentos;
DELETE FROM lancamento_baixas WHERE lancamento_id IN (SELECT id FROM lancamentos WHERE origem = 'adiantamento') OR sem_caixa;
DELETE FROM adiantamentos_fornecedor;
DELETE FROM lancamentos WHERE origem = 'adiantamento';
ALTER TABLE lancamentos DROP CONSTRAINT lancamentos_origem_check;
ALTER TABLE lancamentos ADD CONSTRAINT lancamentos_origem_check
  CHECK (origem IN ('manual','venda','compra','transferencia','conta_fixa','devolucao','nota','devolucao_compra','antecipacao_parcial'));
ALTER TABLE lancamento_baixas DROP COLUMN sem_caixa;
DROP TABLE adiantamento_abatimentos;
DROP TABLE adiantamentos_fornecedor;
