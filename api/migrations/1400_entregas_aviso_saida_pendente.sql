-- ENT-05: marca durável do aviso «saiu para entrega». A saída grava a marca na mesma transação; quem enfileirou os avisos (ou desligou,
-- ou não havia a quem avisar) a limpa. Se o processo cair ou o tempo estourar, a marca fica e o acompanhamento tenta de novo (a chave de
-- idempotência por parada impede mensagem repetida).
-- +goose Up
ALTER TABLE entregas ADD COLUMN aviso_saida_pendente boolean NOT NULL DEFAULT false;
CREATE INDEX entregas_aviso_saida_pendente ON entregas (tenant_id, saiu_em) WHERE aviso_saida_pendente;

-- +goose Down
DROP INDEX entregas_aviso_saida_pendente;
ALTER TABLE entregas DROP COLUMN aviso_saida_pendente;
