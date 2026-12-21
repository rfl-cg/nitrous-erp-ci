-- +goose Up
-- SES-01: «Aparelhos e sessões» em Segurança. Cada sessão é uma família de refresh tokens (family_id, migration 0076); o token vigente
-- da família guarda de onde ela vem. Nunca o User-Agent bruto nem o IP inteiro: só o rótulo curto («Chrome em Android», limitado a 60
-- caracteres pela aplicação) e a rede mascarada («203.0.*.*»), o mesmo que os alertas de segurança já mostram.
-- ultimo_uso_em: instante em que o token foi emitido (login ou renovação), ou seja, a última vez que a sessão foi renovada (até 15 min de atraso).
-- Não é tabela nova: a policy tenant_isolation e os GRANT do nitrous_sys (migration 0038: SELECT e INSERT na tabela inteira) já cobrem as colunas novas.
ALTER TABLE refresh_tokens ADD COLUMN aparelho text, ADD COLUMN ip_rede text, ADD COLUMN ultimo_uso_em timestamptz;

-- +goose Down
ALTER TABLE refresh_tokens DROP COLUMN aparelho, DROP COLUMN ip_rede, DROP COLUMN ultimo_uso_em;
