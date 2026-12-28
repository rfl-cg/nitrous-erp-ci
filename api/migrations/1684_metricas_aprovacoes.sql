-- +goose Up
-- Só o tipo e o estado para o contador agregado de pendências, sem nomes nem ids.
GRANT SELECT (tipo, estado) ON aprovacoes TO nitrous_sys;
CREATE POLICY sys_metricas_pendentes ON aprovacoes FOR SELECT TO nitrous_sys USING (estado='pendente');
-- +goose Down
DROP POLICY sys_metricas_pendentes ON aprovacoes;
REVOKE SELECT (tipo, estado) ON aprovacoes FROM nitrous_sys;
