-- +goose Up
-- V-01b: a devolução reflete no Financeiro. O estorno em dinheiro vira um lançamento de saída (origem "devolucao") e o
-- valor devolvido de uma venda a prazo abate as contas a receber em aberto.
ALTER TABLE lancamentos DROP CONSTRAINT lancamentos_origem_check;
ALTER TABLE lancamentos ADD CONSTRAINT lancamentos_origem_check
  CHECK (origem IN ('manual','venda','compra','caixa','transferencia','conta_fixa','devolucao'));

-- Quanto do valor devolvido abateu contas a receber em aberto da venda (esse trecho não sai em dinheiro nem vira vale).
ALTER TABLE devolucoes ADD COLUMN abatido numeric(14,2) NOT NULL DEFAULT 0 CHECK (abatido >= 0 AND abatido <= valor);

-- Conta de fábrica 1.2.4 "Devolução de vendas" (categoria DRE de mesmo nome): criada aqui e na empresa nova (iam).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_seed_devolucao_financeiro(t uuid) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  IF EXISTS (SELECT 1 FROM plano_contas WHERE tenant_id = t AND codigo = '1.2.4') THEN
    RETURN;
  END IF;
  INSERT INTO plano_contas (id, tenant_id, codigo, nome, nivel, movimentacao, categoria_dre_id, parent_id, sistema)
  SELECT gen_random_uuid(), t, '1.2.4', 'Devolução de vendas', 3, 'pagamento',
    (SELECT c.id FROM categorias_dre c WHERE c.tenant_id = t AND c.parent_id IS NOT NULL AND c.nome = 'Devolução de vendas' LIMIT 1),
    (SELECT p.id FROM plano_contas p WHERE p.tenant_id = t AND p.codigo = '1.2' LIMIT 1), true;
END $$;
-- +goose StatementEnd

SELECT app_seed_devolucao_financeiro(id) FROM tenants;

-- +goose Down
-- Preserva saidas, baixas, valores e origem_id para rastreio no rollback.
-- A versao anterior passa a trata-las como manuais; a observacao registra a origem perdida.
UPDATE lancamentos SET origem = 'manual',
  observacao = concat_ws(E'\n', nullif(observacao, ''), 'Rollback V-01b: origem devolucao, id ' || origem_id::text),
  updated_at = now()
WHERE origem = 'devolucao';
DROP FUNCTION app_seed_devolucao_financeiro(uuid);
DELETE FROM plano_contas WHERE codigo = '1.2.4' AND sistema AND NOT EXISTS (SELECT 1 FROM lancamentos l WHERE l.plano_conta_id = plano_contas.id);
ALTER TABLE devolucoes DROP COLUMN abatido;
ALTER TABLE lancamentos DROP CONSTRAINT lancamentos_origem_check;
ALTER TABLE lancamentos ADD CONSTRAINT lancamentos_origem_check
  CHECK (origem IN ('manual','venda','compra','caixa','transferencia','conta_fixa'));
