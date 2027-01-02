-- +goose Up
SET LOCAL lock_timeout = '10s';

-- FATOR-61C: identidade da linha da compra. A tela e as integrações devolvem o linha_id lido; a gravação casa as linhas por ele
-- (custo e fator de cada uma), em vez de adivinhar pela quantidade ou pela posição. A gravação apaga e recria as linhas, e a
-- identidade vai junto para a linha nova.
ALTER TABLE compra_itens ADD COLUMN linha_id uuid NOT NULL DEFAULT gen_random_uuid();

-- +goose Down
ALTER TABLE compra_itens DROP COLUMN linha_id;
