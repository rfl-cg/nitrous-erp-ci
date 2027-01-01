-- OE-21, custo inicial de cada loja (sem retroativo). Regra, determinística e repetível:
--   * a loja de um produto que JÁ tinha custo médio calculado (itens.custo_medio, a regra «Valor de custo nas compras = médio»)
--     começa com o custo EFETIVO do cadastro (custo + despesas acessórias + outras despesas), que é o que vendas e relatórios
--     leem hoje: nenhum número de hoje muda (regra 11) e cada loja passa a divergir só a partir da próxima movimentação.
--     Não usa itens.custo_medio como valor: ele pode estar defasado depois de uma edição manual do cadastro;
--   * produto sem custo médio calculado fica sem custo próprio na loja (NULL) e segue usando o custo do cadastro;
--   * só preenche o que está vazio, então rodar de novo não muda nada;
--   * cada custo semeado vira uma linha «inicial» no histórico (a primeira linha da curva).
-- O passado não é recalculado: o razão de estoque só acrescenta.

-- +goose Up
WITH semeadas AS (
  UPDATE item_lojas il SET custo_medio = round(i.custo + i.despesas_acessorias + i.outras_despesas, 4)
  FROM itens i
  WHERE i.id = il.item_id AND il.custo_medio IS NULL AND i.custo_medio IS NOT NULL AND i.tipo = 'produto'
  RETURNING il.tenant_id, il.loja_id, il.item_id, il.custo_medio, il.atual
)
INSERT INTO custo_historico (id, tenant_id, loja_id, item_id, custo_antes, custo_depois, saldo, origem, descricao, ator_nome)
SELECT gen_random_uuid(), tenant_id, loja_id, item_id, NULL, custo_medio, atual, 'inicial', 'Custo da empresa levado para a loja (OE-21)', 'Sistema'
FROM semeadas;

-- +goose Down
DELETE FROM custo_historico WHERE origem = 'inicial';
UPDATE item_lojas SET custo_medio = NULL;
