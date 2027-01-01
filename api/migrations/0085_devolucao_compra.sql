-- +goose Up
-- OE-20: devolução ao fornecedor. Itens de uma compra lançada voltam ao fornecedor: o estoque sai pelo custo da compra
-- (origem "devolucao_compra"), o valor abate as contas a pagar em aberto da compra e o que já foi pago vira uma conta a receber
-- do fornecedor (lancamentos de origem "devolucao_compra", plano 2.3.3). A quantidade vai na unidade de compra, como na linha da compra.

CREATE TABLE devolucoes_compra (
  id                uuid PRIMARY KEY,
  tenant_id         uuid NOT NULL REFERENCES tenants(id),
  loja_id           uuid NOT NULL REFERENCES lojas(id),
  codigo            bigint NOT NULL,
  compra_id         uuid NOT NULL REFERENCES compras(id),
  fornecedor_id     uuid NOT NULL REFERENCES pessoas(id),
  valor             numeric(14,2) NOT NULL CHECK (valor >= 0),
  abatido           numeric(14,2) NOT NULL DEFAULT 0 CHECK (abatido >= 0),
  a_receber         numeric(14,2) NOT NULL DEFAULT 0 CHECK (a_receber >= 0),
  estoque_devolvido boolean NOT NULL DEFAULT false,
  observacao        text,
  ator_nome         text,
  created_by        uuid,
  created_at        timestamptz NOT NULL DEFAULT now(),
  CHECK (abatido + a_receber <= valor),
  UNIQUE (tenant_id, loja_id, codigo)
);
CREATE INDEX ON devolucoes_compra (tenant_id, compra_id);
CREATE INDEX ON devolucoes_compra (tenant_id, loja_id, created_at DESC);

CREATE TABLE devolucao_compra_itens (
  tenant_id      uuid NOT NULL REFERENCES tenants(id),
  devolucao_id   uuid NOT NULL REFERENCES devolucoes_compra(id) ON DELETE CASCADE,
  ordem          int NOT NULL,
  compra_ordem   int NOT NULL,
  item_id        uuid NOT NULL REFERENCES itens(id),
  quantidade     numeric(14,3) NOT NULL CHECK (quantidade > 0),
  valor          numeric(14,2) NOT NULL CHECK (valor >= 0),
  PRIMARY KEY (devolucao_id, ordem)
);
CREATE INDEX ON devolucao_compra_itens (tenant_id, devolucao_id, compra_ordem);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['devolucoes_compra','devolucao_compra_itens'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

GRANT SELECT, INSERT, UPDATE, DELETE ON devolucoes_compra, devolucao_compra_itens TO nitrous_app;

ALTER TABLE estoque_movimentos DROP CONSTRAINT estoque_movimentos_origem_check;
ALTER TABLE estoque_movimentos ADD CONSTRAINT estoque_movimentos_origem_check
  CHECK (origem IN ('saldo_inicial','cadastro','ajuste','zerar','transferencia','compra','estorno_compra','venda','estorno_venda','devolucao','migracao','perda','devolucao_compra'));

-- Conta de fábrica 2.3.3 "Devolução de compras" (receita): o crédito a receber do fornecedor. Criada aqui e na empresa nova (iam).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_seed_devolucao_compra_financeiro(t uuid) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  IF EXISTS (SELECT 1 FROM plano_contas WHERE tenant_id = t AND codigo = '2.3.3') THEN
    RETURN;
  END IF;
  INSERT INTO plano_contas (id, tenant_id, codigo, nome, nivel, movimentacao, categoria_dre_id, parent_id, sistema)
  SELECT gen_random_uuid(), t, '2.3.3', 'Devolução de compras', 3, 'recebimento',
    (SELECT c.id FROM categorias_dre c WHERE c.tenant_id = t AND c.parent_id IS NOT NULL AND c.nome = 'Outras receitas' LIMIT 1),
    (SELECT p.id FROM plano_contas p WHERE p.tenant_id = t AND p.codigo = '2.3' LIMIT 1), true;
END $$;
-- +goose StatementEnd

SELECT app_seed_devolucao_compra_financeiro(id) FROM tenants;

-- Quem já editava compras passa a poder devolver ao fornecedor (o grupo pode tirar depois em Grupos de permissão).
UPDATE grupos_acesso
SET permissoes = permissoes || ARRAY['estoque.compras.devolver']
WHERE NOT sistema AND 'estoque.compras.editar' = ANY(permissoes) AND NOT ('estoque.compras.devolver' = ANY(permissoes));

-- O crédito do fornecedor tem origem própria: não se confunde com o estorno de uma devolução de venda (origem "devolucao").
ALTER TABLE lancamentos DROP CONSTRAINT lancamentos_origem_check;
ALTER TABLE lancamentos ADD CONSTRAINT lancamentos_origem_check
  CHECK (origem IN ('manual','venda','compra','transferencia','conta_fixa','devolucao','nota','devolucao_compra'));

SELECT app_fk_tenant();

-- +goose Down
UPDATE grupos_acesso SET permissoes = array_remove(permissoes, 'estoque.compras.devolver');
DROP TABLE devolucao_compra_itens, devolucoes_compra CASCADE;
-- Preserva o crédito no rollback: a conta a receber passa a manual, com a origem registrada na observação.
UPDATE lancamentos SET origem = 'manual', origem_id = NULL,
  observacao = concat_ws(E'\n', nullif(observacao, ''), 'Rollback OE-20: origem devolucao ao fornecedor, id ' || origem_id::text),
  updated_at = now()
WHERE origem = 'devolucao_compra';
ALTER TABLE lancamentos DROP CONSTRAINT lancamentos_origem_check;
ALTER TABLE lancamentos ADD CONSTRAINT lancamentos_origem_check
  CHECK (origem IN ('manual','venda','compra','transferencia','conta_fixa','devolucao','nota'));
DROP FUNCTION app_seed_devolucao_compra_financeiro(uuid);
DELETE FROM plano_contas WHERE codigo = '2.3.3' AND sistema AND NOT EXISTS (SELECT 1 FROM lancamentos l WHERE l.plano_conta_id = plano_contas.id);
DELETE FROM estoque_movimentos WHERE origem = 'devolucao_compra';
ALTER TABLE estoque_movimentos DROP CONSTRAINT estoque_movimentos_origem_check;
ALTER TABLE estoque_movimentos ADD CONSTRAINT estoque_movimentos_origem_check
  CHECK (origem IN ('saldo_inicial','cadastro','ajuste','zerar','transferencia','compra','estorno_compra','venda','estorno_venda','devolucao','migracao','perda'));
