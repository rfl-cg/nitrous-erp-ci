-- YT-02 (antecipa a OE-29): juros, desconto e tarifa da baixa passam a ter a própria conta do plano de contas e, se quiser, o
-- próprio centro de custo. Vazio = como sempre foi: o valor cai na categoria "padrão" da DRE (juros, descontos e tarifas das baixas).
-- A multa acompanha os juros. O saldo da conta bancária não muda: ele já vem de valor + juros + multa - desconto +/- tarifa.

-- +goose Up
ALTER TABLE lancamento_baixas
  ADD COLUMN juros_plano_id uuid REFERENCES plano_contas(id),
  ADD COLUMN juros_centro_id uuid REFERENCES centros_custo(id),
  ADD COLUMN desconto_plano_id uuid REFERENCES plano_contas(id),
  ADD COLUMN desconto_centro_id uuid REFERENCES centros_custo(id),
  ADD COLUMN tarifa_plano_id uuid REFERENCES plano_contas(id),
  ADD COLUMN tarifa_centro_id uuid REFERENCES centros_custo(id),
  ADD CONSTRAINT lancamento_baixas_centro_ck CHECK (
    (juros_centro_id IS NULL OR juros_plano_id IS NOT NULL)
    AND (desconto_centro_id IS NULL OR desconto_plano_id IS NOT NULL)
    AND (tarifa_centro_id IS NULL OR tarifa_plano_id IS NOT NULL));

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE lancamento_baixas
  DROP CONSTRAINT lancamento_baixas_centro_ck,
  DROP COLUMN tarifa_centro_id, DROP COLUMN tarifa_plano_id,
  DROP COLUMN desconto_centro_id, DROP COLUMN desconto_plano_id,
  DROP COLUMN juros_centro_id, DROP COLUMN juros_plano_id;
