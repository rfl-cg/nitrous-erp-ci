-- conversas-57 (L5): o arquivo que o cliente manda no WhatsApp passa a ser guardado (em anexos, entidade 'conversa_midia'). As colunas
-- dizem em que pé está o arquivo de cada mensagem e o que falta para baixá-lo; os padrões valem para as mensagens antigas e para o
-- código antigo (volta de versão segue).
-- midia_estado: '' = sem arquivo; baixando, aguardando (tenta de novo em midia_proxima), guardada, grande, tipo, cota, limite, falhou,
-- apagada. midia_ref, midia_categoria e midia_nome (dado de quem mandou) só ficam enquanto o download está pendente.
-- +goose Up
SET LOCAL lock_timeout = '10s';

ALTER TABLE msg_conversa_msgs
  ADD COLUMN IF NOT EXISTS midia_estado text NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS midia_ref text NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS midia_categoria text NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS midia_nome text NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS midia_tentativas smallint NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS midia_proxima timestamptz;

-- a retenção e a cota olham só o que está guardado; a retomada, só o que falta baixar
CREATE INDEX IF NOT EXISTS msg_conversa_msgs_midia ON msg_conversa_msgs (tenant_id, criado_em) WHERE midia_estado = 'guardada';
CREATE INDEX IF NOT EXISTS msg_conversa_msgs_midia_fila ON msg_conversa_msgs (tenant_id, criado_em) WHERE midia_estado IN ('baixando', 'aguardando');

-- +goose Down
DROP INDEX IF EXISTS msg_conversa_msgs_midia_fila;
DROP INDEX IF EXISTS msg_conversa_msgs_midia;
ALTER TABLE msg_conversa_msgs
  DROP COLUMN IF EXISTS midia_proxima,
  DROP COLUMN IF EXISTS midia_tentativas,
  DROP COLUMN IF EXISTS midia_nome,
  DROP COLUMN IF EXISTS midia_categoria,
  DROP COLUMN IF EXISTS midia_ref,
  DROP COLUMN IF EXISTS midia_estado;
