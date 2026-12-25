-- +goose Up
-- O despachante reserva pela hora em que a entrega venceu (a adiada não passa na frente de evento novo): o índice entrega essa ordem já
-- pronta, e a rodada para no tamanho do lote mesmo com a fila grande.
CREATE INDEX evento_entregas_vencidas ON evento_entregas (proxima_em, seq) WHERE estado IN ('pendente','em_andamento');

-- +goose Down
DROP INDEX evento_entregas_vencidas;
