-- +goose Up
-- Texto de número com no mínimo `minimo` casas e as casas a mais só quando existirem (7.000 e 15.60 como antes, 7.1234567 se houver).
-- +goose StatementBegin
CREATE FUNCTION app_casas(n numeric, minimo integer) RETURNS numeric LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
  SELECT CASE WHEN n = round(n, minimo) THEN round(n, minimo) ELSE trim_scale(n) END
$$;
-- +goose StatementEnd

-- Recria os gatilhos que referenciam as colunas no WHEN ou no UPDATE OF.
DROP TRIGGER evento_encerrar_minimo ON item_lojas;
DROP TRIGGER item_lojas_updated_upd ON item_lojas;
DROP TRIGGER item_precos_updated_upd ON item_precos;

ALTER TABLE pedido_itens
  ALTER COLUMN quantidade TYPE numeric(21,10),
  ALTER COLUMN valor_unit TYPE numeric(20,10),
  ALTER COLUMN custo_unit TYPE numeric(20,10),
  ALTER COLUMN embalagem_qtd TYPE numeric(21,10),
  ALTER COLUMN embalagem_valor TYPE numeric(20,10);
ALTER TABLE compra_itens
  ALTER COLUMN quantidade TYPE numeric(21,10),
  ALTER COLUMN custo_unit TYPE numeric(20,10),
  ALTER COLUMN qtd_recebida TYPE numeric(21,10);
ALTER TABLE compra_recebimento_itens
  ALTER COLUMN quantidade TYPE numeric(21,10),
  ALTER COLUMN qtd_estoque TYPE numeric(21,10),
  ALTER COLUMN custo_unit TYPE numeric(20,10),
  ALTER COLUMN qtd_esperada TYPE numeric(21,10);
ALTER TABLE estoque_movimentos
  ALTER COLUMN quantidade TYPE numeric(21,10),
  ALTER COLUMN saldo_apos TYPE numeric(21,10),
  ALTER COLUMN custo_unit TYPE numeric(20,10);
ALTER TABLE estoque_ajuste_itens
  ALTER COLUMN quantidade TYPE numeric(21,10),
  ALTER COLUMN custo_unit TYPE numeric(20,10);
ALTER TABLE transferencia_itens
  ALTER COLUMN quantidade TYPE numeric(21,10),
  ALTER COLUMN custo_unit TYPE numeric(20,10);
ALTER TABLE item_lojas
  ALTER COLUMN minimo TYPE numeric(21,10),
  ALTER COLUMN maximo TYPE numeric(21,10),
  ALTER COLUMN atual TYPE numeric(21,10),
  ALTER COLUMN custo_medio TYPE numeric(20,10);
ALTER TABLE item_lote_lojas
  ALTER COLUMN atual TYPE numeric(21,10);
ALTER TABLE estoque_movimento_lotes
  ALTER COLUMN quantidade TYPE numeric(21,10);
ALTER TABLE itens
  ALTER COLUMN custo TYPE numeric(20,10),
  ALTER COLUMN custo_medio TYPE numeric(20,10),
  ALTER COLUMN valor_venda TYPE numeric(22,10);
ALTER TABLE item_precos
  ALTER COLUMN valor TYPE numeric(22,10);
ALTER TABLE devolucao_itens
  ALTER COLUMN quantidade TYPE numeric(21,10);
ALTER TABLE devolucao_compra_itens
  ALTER COLUMN quantidade TYPE numeric(21,10);
ALTER TABLE custo_historico
  ALTER COLUMN custo_antes TYPE numeric(20,10),
  ALTER COLUMN custo_depois TYPE numeric(20,10),
  ALTER COLUMN saldo TYPE numeric(21,10);

CREATE TRIGGER evento_encerrar_minimo BEFORE DELETE OR UPDATE OF atual, minimo ON item_lojas
  FOR EACH ROW WHEN (OLD.minimo > 0 AND OLD.atual < OLD.minimo) EXECUTE FUNCTION evento_encerrar_minimo();
CREATE TRIGGER item_lojas_updated_upd BEFORE UPDATE ON item_lojas
  FOR EACH ROW WHEN (OLD.atual IS DISTINCT FROM NEW.atual) EXECUTE FUNCTION app_toca_updated_at();
CREATE TRIGGER item_precos_updated_upd BEFORE UPDATE ON item_precos
  FOR EACH ROW WHEN (OLD.valor IS DISTINCT FROM NEW.valor) EXECUTE FUNCTION app_toca_updated_at();

-- +goose Down
-- Recria os gatilhos que referenciam as colunas no WHEN ou no UPDATE OF.
DROP TRIGGER evento_encerrar_minimo ON item_lojas;
DROP TRIGGER item_lojas_updated_upd ON item_lojas;
DROP TRIGGER item_precos_updated_upd ON item_precos;

ALTER TABLE pedido_itens
  ALTER COLUMN quantidade TYPE numeric(14,3),
  ALTER COLUMN valor_unit TYPE numeric(14,4),
  ALTER COLUMN custo_unit TYPE numeric(14,4),
  ALTER COLUMN embalagem_qtd TYPE numeric(14,3),
  ALTER COLUMN embalagem_valor TYPE numeric(14,4);
ALTER TABLE compra_itens
  ALTER COLUMN quantidade TYPE numeric(14,3),
  ALTER COLUMN custo_unit TYPE numeric(14,4),
  ALTER COLUMN qtd_recebida TYPE numeric(14,3);
ALTER TABLE compra_recebimento_itens
  ALTER COLUMN quantidade TYPE numeric(14,3),
  ALTER COLUMN qtd_estoque TYPE numeric(14,3),
  ALTER COLUMN custo_unit TYPE numeric(14,4),
  ALTER COLUMN qtd_esperada TYPE numeric(14,3);
ALTER TABLE estoque_movimentos
  ALTER COLUMN quantidade TYPE numeric(14,3),
  ALTER COLUMN saldo_apos TYPE numeric(14,3),
  ALTER COLUMN custo_unit TYPE numeric(14,4);
ALTER TABLE estoque_ajuste_itens
  ALTER COLUMN quantidade TYPE numeric(14,3),
  ALTER COLUMN custo_unit TYPE numeric(14,4);
ALTER TABLE transferencia_itens
  ALTER COLUMN quantidade TYPE numeric(14,3),
  ALTER COLUMN custo_unit TYPE numeric(14,4);
ALTER TABLE item_lojas
  ALTER COLUMN minimo TYPE numeric(14,3),
  ALTER COLUMN maximo TYPE numeric(14,3),
  ALTER COLUMN atual TYPE numeric(14,3),
  ALTER COLUMN custo_medio TYPE numeric(14,4);
ALTER TABLE item_lote_lojas
  ALTER COLUMN atual TYPE numeric(14,3);
ALTER TABLE estoque_movimento_lotes
  ALTER COLUMN quantidade TYPE numeric(14,3);
ALTER TABLE itens
  ALTER COLUMN custo TYPE numeric(14,4),
  ALTER COLUMN custo_medio TYPE numeric(14,4),
  ALTER COLUMN valor_venda TYPE numeric(14,2);
ALTER TABLE item_precos
  ALTER COLUMN valor TYPE numeric(14,2);
ALTER TABLE devolucao_itens
  ALTER COLUMN quantidade TYPE numeric(14,3);
ALTER TABLE devolucao_compra_itens
  ALTER COLUMN quantidade TYPE numeric(14,3);
ALTER TABLE custo_historico
  ALTER COLUMN custo_antes TYPE numeric(14,4),
  ALTER COLUMN custo_depois TYPE numeric(14,4),
  ALTER COLUMN saldo TYPE numeric(14,3);

CREATE TRIGGER evento_encerrar_minimo BEFORE DELETE OR UPDATE OF atual, minimo ON item_lojas
  FOR EACH ROW WHEN (OLD.minimo > 0 AND OLD.atual < OLD.minimo) EXECUTE FUNCTION evento_encerrar_minimo();
CREATE TRIGGER item_lojas_updated_upd BEFORE UPDATE ON item_lojas
  FOR EACH ROW WHEN (OLD.atual IS DISTINCT FROM NEW.atual) EXECUTE FUNCTION app_toca_updated_at();
CREATE TRIGGER item_precos_updated_upd BEFORE UPDATE ON item_precos
  FOR EACH ROW WHEN (OLD.valor IS DISTINCT FROM NEW.valor) EXECUTE FUNCTION app_toca_updated_at();

DROP FUNCTION app_casas(numeric, integer);
