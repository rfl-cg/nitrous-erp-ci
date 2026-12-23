-- AG-14: a tarefa da Agenda nasce de qualquer registro (lançamento, compra, item e nota fiscal), não só do orçamento, do cliente e da visita.
-- Sem tabela nova: só amplia o CHECK de origem_tipo. Apagar o registro de origem não apaga a tarefa (origem_id não é FK).
-- +goose Up
ALTER TABLE agenda_itens DROP CONSTRAINT agenda_itens_origem_tipo_check;
ALTER TABLE agenda_itens ADD CONSTRAINT agenda_itens_origem_tipo_check
  CHECK (origem_tipo IN ('', 'pedido', 'pessoa', 'visita', 'lancamento', 'compra', 'item', 'nota'));

-- +goose Down
UPDATE agenda_itens SET origem_tipo = '', origem_id = NULL WHERE origem_tipo IN ('lancamento', 'compra', 'item', 'nota');
ALTER TABLE agenda_itens DROP CONSTRAINT agenda_itens_origem_tipo_check;
ALTER TABLE agenda_itens ADD CONSTRAINT agenda_itens_origem_tipo_check CHECK (origem_tipo IN ('', 'pedido', 'pessoa', 'visita'));
