-- +goose Up
-- REC-02: tolerância de recebimento. O que chegou pode passar do pedido até a tolerância da empresa
-- (estoque_config.config -> tolerancia_recebimento_pct, de 0 a 100); a regra fina fica no service. O CHECK da 0086
-- (qtd_recebida <= quantidade) vira um teto fixo de segurança: no máximo o dobro do pedido.
-- +goose StatementBegin
DO $$
DECLARE r record;
BEGIN
  FOR r IN SELECT conname FROM pg_constraint
           WHERE conrelid = 'compra_itens'::regclass AND contype = 'c' AND pg_get_constraintdef(oid) LIKE '%qtd_recebida%'
  LOOP
    EXECUTE format('ALTER TABLE compra_itens DROP CONSTRAINT %I', r.conname);
  END LOOP;
END $$;
-- +goose StatementEnd
ALTER TABLE compra_itens ADD CONSTRAINT compra_itens_qtd_recebida_check
  CHECK (qtd_recebida >= 0 AND qtd_recebida <= quantidade * 2);

-- +goose Down
-- Atenção: falha se alguma linha já tiver recebido a mais que o pedido (não ajustamos qtd_recebida sozinhos); resolva a sobra antes.
ALTER TABLE compra_itens DROP CONSTRAINT compra_itens_qtd_recebida_check;
ALTER TABLE compra_itens ADD CONSTRAINT compra_itens_qtd_recebida_check CHECK (qtd_recebida >= 0 AND qtd_recebida <= quantidade);
