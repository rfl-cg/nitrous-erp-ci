-- OE-10: a linha de compra e a de venda lembram em qual embalagem foi digitada. O estoque, o fiscal e os relatórios seguem na
-- unidade base: `compra_itens.quantidade` e `pedido_itens.quantidade` continuam sendo o que o estoque lança (a venda grava a
-- quantidade já convertida); a embalagem guarda só o que o usuário digitou, para mostrar e editar a linha como foi feita.

-- +goose Up
ALTER TABLE compra_itens
  ADD COLUMN embalagem_id uuid REFERENCES item_embalagens(id) ON DELETE SET NULL,
  ADD COLUMN embalagem_sigla text;
ALTER TABLE pedido_itens
  ADD COLUMN embalagem_id uuid REFERENCES item_embalagens(id) ON DELETE SET NULL,
  ADD COLUMN embalagem_sigla text,
  ADD COLUMN embalagem_fator numeric(14,4) CHECK (embalagem_fator IS NULL OR embalagem_fator > 0),
  ADD COLUMN embalagem_qtd numeric(14,3) CHECK (embalagem_qtd IS NULL OR embalagem_qtd > 0),
  ADD COLUMN embalagem_valor numeric(14,4);

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE pedido_itens DROP COLUMN embalagem_valor, DROP COLUMN embalagem_qtd, DROP COLUMN embalagem_fator, DROP COLUMN embalagem_sigla, DROP COLUMN embalagem_id;
ALTER TABLE compra_itens DROP COLUMN embalagem_sigla, DROP COLUMN embalagem_id;
