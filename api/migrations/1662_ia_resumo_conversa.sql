-- IA-V2-03: memória da conversa com resumo. As mensagens mais antigas que a janela recente viram um resumo rolante, guardado na própria conversa
-- (sem tabela nova: a política de linha e a chave composta de ia_conversas já valem). `resumo_msgs` conta quantas mensagens (em ordem de gravação) o resumo cobre.
-- +goose Up
ALTER TABLE ia_conversas
  ADD COLUMN resumo       text NOT NULL DEFAULT '' CHECK (length(resumo) <= 4000),
  ADD COLUMN resumo_msgs  integer NOT NULL DEFAULT 0 CHECK (resumo_msgs >= 0),
  ADD COLUMN resumo_em    timestamptz;

-- +goose Down
ALTER TABLE ia_conversas DROP COLUMN resumo, DROP COLUMN resumo_msgs, DROP COLUMN resumo_em;
