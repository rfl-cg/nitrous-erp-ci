-- +goose Up
-- REG-01: o código da própria entrega liga o que o consumidor gravou ao evento (e, por eventos.operacao_id, à tela).
-- Fica em outra migration que a 2600: o despachante trava «eventos» e «evento_entregas» juntas, e assim cada transação
-- pede uma só das duas, sem risco de impasse na troca de versão.
SET LOCAL lock_timeout = '10s';
ALTER TABLE evento_entregas ADD COLUMN operacao_id text;
GRANT UPDATE (operacao_id) ON evento_entregas TO nitrous_sys;

-- +goose Down
ALTER TABLE evento_entregas DROP COLUMN operacao_id;
