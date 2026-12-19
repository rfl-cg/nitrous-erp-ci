-- X-37: eventos de vínculo de pagamento da NT 2026.006 v1.01. `vinculo_pagamento` é o 110300 (liga uma transação de pagamento a uma nota
-- já autorizada) e `cancelamento_vinculo` é o 110001 (cancelamento de evento, NT 2025.002 RTC §8.13) que desfaz um 110300.
-- A sequência do 110300 numera os vínculos da nota (1 a 20); o 110001 usa a sequência do evento que cancela (MOC P15), então um 110300 só
-- tem um cancelamento vivo (o índice nota_eventos_sequencia_uq já impede o segundo). `texto` guarda o identificador da transação.
-- `transacao_id` aponta a transação do 110300; `alvo_id`, o 110300 que o 110001 cancela.

-- +goose Up
ALTER TABLE nota_eventos DROP CONSTRAINT nota_eventos_tipo_check;
ALTER TABLE nota_eventos ADD CONSTRAINT nota_eventos_tipo_check
  CHECK (tipo IN ('cancelamento', 'cancelamento_substituicao', 'carta_correcao', 'vinculo_pagamento', 'cancelamento_vinculo'));

ALTER TABLE nota_eventos ADD COLUMN transacao_id uuid REFERENCES fiscal_transacoes_pagamento(id);
ALTER TABLE nota_eventos ADD COLUMN alvo_id uuid REFERENCES nota_eventos(id);
ALTER TABLE nota_eventos ADD CONSTRAINT nota_eventos_vinculo_ck CHECK (
  (tipo = 'vinculo_pagamento' AND transacao_id IS NOT NULL AND alvo_id IS NULL)
  OR (tipo = 'cancelamento_vinculo' AND alvo_id IS NOT NULL AND transacao_id IS NULL)
  OR (tipo NOT IN ('vinculo_pagamento', 'cancelamento_vinculo') AND transacao_id IS NULL AND alvo_id IS NULL));
CREATE INDEX nota_eventos_transacao_idx ON nota_eventos (tenant_id, transacao_id) WHERE transacao_id IS NOT NULL;
CREATE INDEX nota_eventos_alvo_idx ON nota_eventos (tenant_id, alvo_id) WHERE alvo_id IS NOT NULL;

SELECT app_fk_tenant();

-- +goose Down
-- Mantém o histórico fiscal dos eventos já registrados: só some o que não cabe mais no esquema antigo.
DELETE FROM nota_eventos WHERE tipo = 'cancelamento_vinculo';
DELETE FROM nota_eventos WHERE tipo = 'vinculo_pagamento';
DROP INDEX nota_eventos_alvo_idx;
DROP INDEX nota_eventos_transacao_idx;
ALTER TABLE nota_eventos DROP CONSTRAINT nota_eventos_vinculo_ck;
ALTER TABLE nota_eventos DROP COLUMN alvo_id;
ALTER TABLE nota_eventos DROP COLUMN transacao_id;
ALTER TABLE nota_eventos DROP CONSTRAINT nota_eventos_tipo_check;
ALTER TABLE nota_eventos ADD CONSTRAINT nota_eventos_tipo_check
  CHECK (tipo IN ('cancelamento', 'cancelamento_substituicao', 'carta_correcao'));
