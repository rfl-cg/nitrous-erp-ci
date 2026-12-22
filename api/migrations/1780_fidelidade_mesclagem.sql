-- +goose Up
-- FID-03: os pontos acompanham o cadastro que fica na mesclagem. O livro continua só de inclusão; o motivo novo marca as linhas que
-- zeram o absorvido (estorno, ou ganho quando ele estava devendo) e as que entram no que fica (ganho, ou estorno para a dívida).
ALTER TABLE fidelidade_movimentos DROP CONSTRAINT fidelidade_movimentos_motivo_check;
ALTER TABLE fidelidade_movimentos ADD CONSTRAINT fidelidade_movimentos_motivo_check
  CHECK (motivo IN ('venda','ajuste','resgate_cancelado','resgate','devolucao','cancelamento','expiracao','mesclagem'));
ALTER TABLE fidelidade_movimentos DROP CONSTRAINT fidelidade_movimentos_check;
ALTER TABLE fidelidade_movimentos ADD CONSTRAINT fidelidade_movimentos_check
  CHECK ((tipo = 'ganho' AND pontos > 0 AND motivo IN ('venda','ajuste','resgate_cancelado','mesclagem'))
      OR (tipo = 'resgate' AND pontos < 0 AND motivo = 'resgate')
      OR (tipo = 'estorno' AND pontos <= 0 AND motivo IN ('devolucao','cancelamento','ajuste','mesclagem'))
      OR (tipo = 'expiracao' AND pontos < 0 AND motivo = 'expiracao'));

-- +goose Down
-- só volta se nenhuma mesclagem tiver transferido pontos (o livro não se apaga)
ALTER TABLE fidelidade_movimentos DROP CONSTRAINT fidelidade_movimentos_check;
ALTER TABLE fidelidade_movimentos ADD CONSTRAINT fidelidade_movimentos_check
  CHECK ((tipo = 'ganho' AND pontos > 0 AND motivo IN ('venda','ajuste','resgate_cancelado'))
      OR (tipo = 'resgate' AND pontos < 0 AND motivo = 'resgate')
      OR (tipo = 'estorno' AND pontos <= 0 AND motivo IN ('devolucao','cancelamento','ajuste'))
      OR (tipo = 'expiracao' AND pontos < 0 AND motivo = 'expiracao'));
ALTER TABLE fidelidade_movimentos DROP CONSTRAINT fidelidade_movimentos_motivo_check;
ALTER TABLE fidelidade_movimentos ADD CONSTRAINT fidelidade_movimentos_motivo_check
  CHECK (motivo IN ('venda','ajuste','resgate_cancelado','resgate','devolucao','cancelamento','expiracao'));
