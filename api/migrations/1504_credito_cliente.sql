-- OE-29b: adiantamento e crédito do cliente. O dinheiro recebido adiantado (ou o excedente de um pagamento) entra na conta bancária
-- por um lançamento a receber já quitado (origem "adiantamento", que a migração 1250 já aceita; plano 2.3.4, fora da DRE: não é receita)
-- e vira crédito do cliente. O crédito é usado numa baixa de conta a receber (lancamento_baixas.credito_id): a baixa quita o título,
-- não move dinheiro (é uma baixa «sem caixa», a mesma do abatimento de adiantamento do fornecedor, FIN-10) e é quem reconhece a receita.
-- O saldo do crédito é o valor menos as baixas ativas; estornar a baixa devolve o saldo.
-- Não mexe em lancamentos_origem_check: a lista da 1250 já traz «adiantamento» (e outras migrações podem acrescentar origens sem conflito).

-- +goose Up
CREATE TABLE creditos_cliente (
  id             uuid PRIMARY KEY,
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id        uuid NOT NULL REFERENCES lojas(id),
  cliente_id     uuid NOT NULL REFERENCES pessoas(id),
  lancamento_id  uuid NOT NULL REFERENCES lancamentos(id),
  origem         text NOT NULL CHECK (origem IN ('adiantamento','excedente')),
  valor          numeric(14,2) NOT NULL CHECK (valor > 0),
  data           date NOT NULL,
  observacao     text,
  cancelado_em   timestamptz,
  ator_nome      text,
  created_by     uuid,
  created_at     timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX creditos_cliente_cliente_idx ON creditos_cliente (tenant_id, cliente_id, data);
CREATE UNIQUE INDEX creditos_cliente_lancamento_uk ON creditos_cliente (lancamento_id);
CREATE INDEX creditos_cliente_loja_idx ON creditos_cliente (tenant_id, loja_id); -- FK composta (tenant_id, loja_id): exigida por TestArquiteturaFKCompostaTemIndice
ALTER TABLE creditos_cliente ENABLE ROW LEVEL SECURITY;
ALTER TABLE creditos_cliente FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON creditos_cliente USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- Devolução do adiantamento: o dinheiro do crédito que sobrou volta ao cliente (saída da conta bancária, plano 2.3.2, origem "adiantamento"),
-- e o valor sai do saldo do crédito.
CREATE TABLE credito_devolucoes (
  id             uuid PRIMARY KEY,
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  credito_id     uuid NOT NULL REFERENCES creditos_cliente(id),
  lancamento_id  uuid NOT NULL REFERENCES lancamentos(id),
  valor          numeric(14,2) NOT NULL CHECK (valor > 0),
  data           date NOT NULL,
  observacao     text,
  desfeita_em    timestamptz, -- devolução desfeita (a saída foi estornada): o valor volta ao saldo do crédito
  ator_nome      text,
  created_by     uuid,
  created_at     timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX credito_devolucoes_credito_idx ON credito_devolucoes (tenant_id, credito_id);
CREATE INDEX credito_devolucoes_lancamento_idx ON credito_devolucoes (tenant_id, lancamento_id);
ALTER TABLE credito_devolucoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE credito_devolucoes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON credito_devolucoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- A baixa paga com crédito do cliente: só o valor (sem juros, multa, desconto nem tarifa) e sem movimento de caixa (sem_caixa, da 1250).
ALTER TABLE lancamento_baixas
  ADD COLUMN credito_id uuid REFERENCES creditos_cliente(id),
  ADD CONSTRAINT lancamento_baixas_credito_ck CHECK (
    credito_id IS NULL OR (sem_caixa AND juros = 0 AND multa = 0 AND desconto = 0 AND tarifa = 0));
CREATE INDEX lancamento_baixas_credito_idx ON lancamento_baixas (tenant_id, credito_id) WHERE credito_id IS NOT NULL;

-- Conta de fábrica 2.3.4 "Adiantamentos de clientes": sem categoria da DRE (é dívida com o cliente, não receita). Criada aqui e na empresa nova (iam).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_seed_credito_cliente_financeiro(t uuid) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  IF EXISTS (SELECT 1 FROM plano_contas WHERE tenant_id = t AND codigo = '2.3.4') THEN
    RETURN;
  END IF;
  INSERT INTO plano_contas (id, tenant_id, codigo, nome, nivel, movimentacao, categoria_dre_id, parent_id, sistema)
  SELECT gen_random_uuid(), t, '2.3.4', 'Adiantamentos de clientes', 3, 'recebimento', NULL,
    (SELECT p.id FROM plano_contas p WHERE p.tenant_id = t AND p.codigo = '2.3' LIMIT 1), true;
END $$;
-- +goose StatementEnd

SELECT app_seed_credito_cliente_financeiro(id) FROM tenants;

SELECT app_fk_tenant();

-- +goose Down
-- ATENÇÃO: o rollback NÃO é seguro depois que houve crédito usado ou devolvido. Apagar as tabelas perde o vínculo entre as baixas pagas com
-- crédito e o adiantamento (a baixa continua quitando a conta, mas o dinheiro do adiantamento passa a parecer receita avulsa), e a devolução
-- vira uma saída solta. Antes de reverter, estorne as baixas pagas com crédito (lancamento_baixas.credito_id) e cancele os créditos.
ALTER TABLE lancamento_baixas DROP CONSTRAINT lancamento_baixas_credito_ck, DROP COLUMN credito_id;
DROP TABLE credito_devolucoes;
DROP TABLE creditos_cliente;
DROP FUNCTION app_seed_credito_cliente_financeiro(uuid);
