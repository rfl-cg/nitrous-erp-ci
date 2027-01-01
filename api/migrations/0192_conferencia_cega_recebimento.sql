-- +goose Up
-- YT-10: conferência cega no recebimento da compra. A opção por loja fica em estoque_config (JSON); aqui só o que o recebimento guarda:
-- se foi feito às cegas, o que a linha esperava receber no momento (para ver a divergência depois) e a observação de avaria.
ALTER TABLE compra_recebimentos
  ADD COLUMN conferencia_cega boolean NOT NULL DEFAULT false;
ALTER TABLE compra_recebimento_itens
  ADD COLUMN qtd_esperada numeric(14,3) CHECK (qtd_esperada IS NULL OR qtd_esperada >= 0),
  ADD COLUMN avaria       text CHECK (avaria IS NULL OR length(avaria) <= 200);

-- Nenhuma tabela nova nem chave estrangeira nova: as duas tabelas já têm tenant_isolation e entram em TestIsolamento*.
SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE compra_recebimento_itens DROP COLUMN avaria, DROP COLUMN qtd_esperada;
ALTER TABLE compra_recebimentos DROP COLUMN conferencia_cega;
