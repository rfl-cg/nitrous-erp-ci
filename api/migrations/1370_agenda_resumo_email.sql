-- +goose Up
-- AG-10: «Sua agenda de hoje» por e-mail. Preferência por pessoa (desligada por padrão), na hora de Brasília. resumo_ultimo_dia guarda o
-- último dia já tratado: o agendador reserva o dia antes de enviar, então duas rodadas ou duas instâncias não repetem o e-mail.
ALTER TABLE agenda_preferencias
  ADD COLUMN resumo_email      boolean  NOT NULL DEFAULT false,
  ADD COLUMN resumo_hora       smallint NOT NULL DEFAULT 8 CHECK (resumo_hora BETWEEN 0 AND 23),
  ADD COLUMN resumo_ultimo_dia date;

-- Índice parcial: a descoberta do agendador (a cada minuto) só olha quem ligou o resumo.
CREATE INDEX agenda_preferencias_resumo_idx ON agenda_preferencias (tenant_id) WHERE resumo_email;

-- O agendador não tem empresa de partida: o papel nitrous_sys só descobre quais empresas têm resumo ligado (nunca lê o conteúdo).
GRANT SELECT (tenant_id, resumo_email, resumo_hora, resumo_ultimo_dia) ON agenda_preferencias TO nitrous_sys;
CREATE POLICY sys_resumo ON agenda_preferencias FOR SELECT TO nitrous_sys USING (resumo_email);

-- +goose Down
DROP INDEX agenda_preferencias_resumo_idx;
DROP POLICY sys_resumo ON agenda_preferencias;
REVOKE SELECT (tenant_id, resumo_email, resumo_hora, resumo_ultimo_dia) ON agenda_preferencias FROM nitrous_sys;
ALTER TABLE agenda_preferencias DROP COLUMN resumo_ultimo_dia, DROP COLUMN resumo_hora, DROP COLUMN resumo_email;
