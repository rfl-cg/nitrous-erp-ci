-- X-30b: atividade do Simples (cAtivSN, NT 2026.005) escolhida só para este item da nota. Nulo = automática
-- (a da loja, ou 90 sugerido a partir de 2027 em devolução, transferência, remessa e bonificação).
-- +goose Up
ALTER TABLE nota_itens ADD COLUMN atividade_sn text CHECK (atividade_sn IN ('01', '02', '03', '04', '90'));

-- +goose Down
ALTER TABLE nota_itens DROP COLUMN atividade_sn;
