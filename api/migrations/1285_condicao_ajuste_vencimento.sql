-- +goose Up
-- FIN-12: o que fazer quando o vencimento de uma parcela cai em sábado, domingo ou feriado. «manter» é o comportamento de sempre.
ALTER TABLE condicoes_pagamento
  ADD COLUMN ajuste_vencimento text NOT NULL DEFAULT 'manter' CHECK (ajuste_vencimento IN ('manter', 'proximo_dia_util', 'dia_util_anterior'));

-- +goose Down
ALTER TABLE condicoes_pagamento DROP COLUMN ajuste_vencimento;
