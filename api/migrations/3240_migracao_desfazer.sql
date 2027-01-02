-- +goose Up
-- Desfazer a importação do GestãoClick de um recurso numa loja (TROCA-78, lacuna L3): roda na mesma fila das execuções (uma por
-- vez na empresa) com o tipo «desfazer», e o estorno do saldo é um movimento com origem própria («estorno_migracao»). Nenhum
-- movimento é apagado.
ALTER TABLE migracao_gc_execucoes DROP CONSTRAINT migracao_gc_execucoes_tipo_check;
ALTER TABLE migracao_gc_execucoes ADD CONSTRAINT migracao_gc_execucoes_tipo_check CHECK (tipo IN ('migracao', 'previa', 'desfazer'));

ALTER TABLE estoque_movimentos DROP CONSTRAINT estoque_movimentos_origem_check;
ALTER TABLE estoque_movimentos ADD CONSTRAINT estoque_movimentos_origem_check
  CHECK (origem IN ('saldo_inicial','cadastro','ajuste','zerar','transferencia','compra','estorno_compra','venda','estorno_venda','devolucao','migracao','perda','devolucao_compra','contagem','estorno_contagem','estorno_migracao'));

-- Uma operação por empresa, de qualquer tipo que grave (importação ou desfazer); a prévia, que só lê, tem a sua vaga.
DROP INDEX migracao_gc_execucoes_ativa;
CREATE UNIQUE INDEX migracao_gc_execucoes_ativa ON migracao_gc_execucoes (tenant_id, (tipo = 'previa')) WHERE status IN ('pendente','executando');

-- Anexo, anotação, agenda e aprovação apontam a conta sem chave estrangeira. Quem grava um deles espera o desfazer que já travou a
-- conta e, se ela foi excluída nesse meio-tempo, é recusado em vez de ficar solto. Conta excluída antes segue como era.
-- +goose StatementBegin
CREATE FUNCTION app_travar_conta_ligada() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  conta uuid := (to_jsonb(NEW) ->> TG_ARGV[0])::uuid;
  excluida timestamptz;
BEGIN
  SELECT deleted_at INTO excluida FROM lancamentos WHERE id = conta;
  IF NOT FOUND OR excluida IS NOT NULL THEN
    RETURN NEW;
  END IF;
  SELECT deleted_at INTO excluida FROM lancamentos WHERE id = conta FOR SHARE;
  IF excluida IS NOT NULL THEN
    RAISE EXCEPTION 'a conta foi excluída enquanto o registro era gravado' USING ERRCODE = '40001';
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER anexos_travam_conta BEFORE INSERT ON anexos FOR EACH ROW WHEN (NEW.entidade = 'lancamento') EXECUTE FUNCTION app_travar_conta_ligada('entidade_id');
CREATE TRIGGER anotacoes_travam_conta BEFORE INSERT ON anotacoes FOR EACH ROW WHEN (NEW.entidade = 'lancamento') EXECUTE FUNCTION app_travar_conta_ligada('entidade_id');
CREATE TRIGGER agenda_trava_conta BEFORE INSERT OR UPDATE OF origem_tipo, origem_id ON agenda_itens FOR EACH ROW WHEN (NEW.origem_tipo = 'lancamento') EXECUTE FUNCTION app_travar_conta_ligada('origem_id');
CREATE TRIGGER aprovacoes_travam_conta BEFORE INSERT ON aprovacoes FOR EACH ROW WHEN (NEW.tipo = 'pagamento') EXECUTE FUNCTION app_travar_conta_ligada('alvo_id');

-- +goose Down
DROP TRIGGER aprovacoes_travam_conta ON aprovacoes;
DROP TRIGGER agenda_trava_conta ON agenda_itens;
DROP TRIGGER anotacoes_travam_conta ON anotacoes;
DROP TRIGGER anexos_travam_conta ON anexos;
DROP FUNCTION app_travar_conta_ligada();

-- o extrato não perde linha: o estorno vira um ajuste sem documento, e o saldo continua igual à soma dos movimentos
UPDATE estoque_movimentos SET origem = 'ajuste', origem_id = NULL WHERE origem = 'estorno_migracao';
ALTER TABLE estoque_movimentos DROP CONSTRAINT estoque_movimentos_origem_check;
ALTER TABLE estoque_movimentos ADD CONSTRAINT estoque_movimentos_origem_check
  CHECK (origem IN ('saldo_inicial','cadastro','ajuste','zerar','transferencia','compra','estorno_compra','venda','estorno_venda','devolucao','migracao','perda','devolucao_compra','contagem','estorno_contagem'));

DELETE FROM migracao_gc_execucoes WHERE tipo = 'desfazer';
DROP INDEX migracao_gc_execucoes_ativa;
CREATE UNIQUE INDEX migracao_gc_execucoes_ativa ON migracao_gc_execucoes (tenant_id, tipo) WHERE status IN ('pendente','executando');
ALTER TABLE migracao_gc_execucoes DROP CONSTRAINT migracao_gc_execucoes_tipo_check;
ALTER TABLE migracao_gc_execucoes ADD CONSTRAINT migracao_gc_execucoes_tipo_check CHECK (tipo IN ('migracao', 'previa'));
