-- +goose Up
-- FID-03: os pontos acompanham o cadastro que fica na mesclagem. O livro continua só de inclusão; os motivos novos marcam as linhas do
-- acerto (baixa do usado no lote, cópia dos lotes do absorvido) e a dívida trazida (ver platform/pontos/mesclagem.go).
ALTER TABLE fidelidade_movimentos DROP CONSTRAINT fidelidade_movimentos_motivo_check;
ALTER TABLE fidelidade_movimentos ADD CONSTRAINT fidelidade_movimentos_motivo_check
  CHECK (motivo IN ('venda','ajuste','resgate_cancelado','resgate','devolucao','cancelamento','expiracao','mesclagem','mesclagem_divida'));
ALTER TABLE fidelidade_movimentos DROP CONSTRAINT fidelidade_movimentos_check;
ALTER TABLE fidelidade_movimentos ADD CONSTRAINT fidelidade_movimentos_check
  CHECK ((tipo = 'ganho' AND pontos > 0 AND motivo IN ('venda','ajuste','resgate_cancelado','mesclagem','mesclagem_divida'))
      OR (tipo = 'resgate' AND pontos < 0 AND motivo = 'resgate')
      OR (tipo = 'estorno' AND pontos <= 0 AND motivo IN ('devolucao','cancelamento','ajuste','mesclagem','mesclagem_divida'))
      OR (tipo = 'expiracao' AND pontos < 0 AND motivo = 'expiracao'));

-- as cópias de um lote e a dívida de um cliente são procuradas na devolução e na conta do que vence
CREATE INDEX fidelidade_movimentos_divida ON fidelidade_movimentos (tenant_id, cliente_id, id DESC) WHERE motivo = 'mesclagem_divida';

-- +goose Down
-- só volta se nenhuma mesclagem tiver transferido pontos (o livro não se apaga)
DROP INDEX fidelidade_movimentos_divida;
ALTER TABLE fidelidade_movimentos DROP CONSTRAINT fidelidade_movimentos_check;
ALTER TABLE fidelidade_movimentos ADD CONSTRAINT fidelidade_movimentos_check
  CHECK ((tipo = 'ganho' AND pontos > 0 AND motivo IN ('venda','ajuste','resgate_cancelado'))
      OR (tipo = 'resgate' AND pontos < 0 AND motivo = 'resgate')
      OR (tipo = 'estorno' AND pontos <= 0 AND motivo IN ('devolucao','cancelamento','ajuste'))
      OR (tipo = 'expiracao' AND pontos < 0 AND motivo = 'expiracao'));
ALTER TABLE fidelidade_movimentos DROP CONSTRAINT fidelidade_movimentos_motivo_check;
ALTER TABLE fidelidade_movimentos ADD CONSTRAINT fidelidade_movimentos_motivo_check
  CHECK (motivo IN ('venda','ajuste','resgate_cancelado','resgate','devolucao','cancelamento','expiracao'));
