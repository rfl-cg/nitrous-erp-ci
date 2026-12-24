-- conversas-57 (L5): o arquivo que o cliente manda no WhatsApp passa a ser guardado (em anexos, entidade 'conversa_midia'). A coluna diz em
-- que pé está o arquivo de cada mensagem; o padrão '' vale para as mensagens antigas e para o código antigo (volta de versão segue).
-- '' = sem arquivo; baixando, guardada, grande, tipo, cota, falhou, apagada.
-- +goose Up
SET LOCAL lock_timeout = '10s';

ALTER TABLE msg_conversa_msgs ADD COLUMN IF NOT EXISTS midia_estado text NOT NULL DEFAULT '';

-- a retenção e a cota olham só o que está guardado
CREATE INDEX IF NOT EXISTS msg_conversa_msgs_midia ON msg_conversa_msgs (tenant_id, criado_em) WHERE midia_estado = 'guardada';

-- +goose Down
DROP INDEX IF EXISTS msg_conversa_msgs_midia;
ALTER TABLE msg_conversa_msgs DROP COLUMN IF EXISTS midia_estado;
