-- +goose Up
-- DB-01: registro único de rotinas de retenção (platform/retencao). Esta migration dá às rotinas novas só o mínimo: para o
-- nitrous_sys, SELECT das colunas do filtro e DELETE
-- limitado pela própria policy ao que já venceu (mesmo que a rotina erre, o banco recusa apagar linha dentro do prazo).
-- Os índices por data estão na 1536 (CONCURRENTLY, fora de transação).
-- Nada fiscal, financeiro nem de auditoria entra aqui (lista de protegidas em platform/retencao/protegidas.go).
-- Prazos: telegram_codigos 30 dias depois de vencer, cliente_portal_links 180 dias depois de vencer, webhook_entregas 90 dias (só entregas já encerradas), refresh_tokens 30 dias depois de vencer, oauth_codigos
-- 7 dias e oauth_tokens 30 dias depois de vencer, senha_redefinicoes 90 dias depois de vencer, email_codigos 7 dias depois de
-- vencer, integracoes_eventos 180 dias, geocodificacoes 365 dias, importacoes abandonadas na etapa de
-- mapeamento 30 dias.


-- Tabelas que o nitrous_sys já lê inteiras (migration 0038): só falta o DELETE, preso ao prazo. `codigos_envios` fica de fora: a rotina
-- do WA-03 (platform/retencao, «whatsapp-codigos») já a apaga e a migration 1499 deu o DELETE.
GRANT DELETE ON refresh_tokens, oauth_codigos, oauth_tokens TO nitrous_sys;
CREATE POLICY sys_expurgar ON refresh_tokens FOR DELETE TO nitrous_sys USING (expires_at < now() - interval '30 days');
CREATE POLICY sys_expurgar ON oauth_codigos FOR DELETE TO nitrous_sys USING (expires_at < now() - interval '7 days');
CREATE POLICY sys_expurgar ON oauth_tokens FOR DELETE TO nitrous_sys USING (expires_at < now() - interval '30 days');

-- A rotina de mk_eventos (0163) passa a apagar em lotes por id.
GRANT SELECT (id) ON mk_eventos TO nitrous_sys;

-- Tabelas novas para o nitrous_sys: SELECT só das colunas do filtro, e a leitura também presa ao prazo.
GRANT SELECT (id, estado, criado_em), DELETE ON webhook_entregas TO nitrous_sys;
CREATE POLICY sys_expurgo_ler ON webhook_entregas FOR SELECT TO nitrous_sys USING (estado <> 'pendente' AND criado_em < now() - interval '90 days');
CREATE POLICY sys_expurgar ON webhook_entregas FOR DELETE TO nitrous_sys USING (estado <> 'pendente' AND criado_em < now() - interval '90 days');

GRANT SELECT (id, expires_at), DELETE ON senha_redefinicoes TO nitrous_sys;
CREATE POLICY sys_expurgo_ler ON senha_redefinicoes FOR SELECT TO nitrous_sys USING (expires_at < now() - interval '90 days');
CREATE POLICY sys_expurgar ON senha_redefinicoes FOR DELETE TO nitrous_sys USING (expires_at < now() - interval '90 days');

GRANT SELECT (id, expira_em), DELETE ON email_codigos TO nitrous_sys;
CREATE POLICY sys_expurgo_ler ON email_codigos FOR SELECT TO nitrous_sys USING (expira_em < now() - interval '7 days');
CREATE POLICY sys_expurgar ON email_codigos FOR DELETE TO nitrous_sys USING (expira_em < now() - interval '7 days');

GRANT SELECT (id, em), DELETE ON integracoes_eventos TO nitrous_sys;
CREATE POLICY sys_expurgo_ler ON integracoes_eventos FOR SELECT TO nitrous_sys USING (em < now() - interval '180 days');
CREATE POLICY sys_expurgar ON integracoes_eventos FOR DELETE TO nitrous_sys USING (em < now() - interval '180 days');

GRANT SELECT (id, consultado_em), DELETE ON geocodificacoes TO nitrous_sys;
CREATE POLICY sys_expurgo_ler ON geocodificacoes FOR SELECT TO nitrous_sys USING (consultado_em < now() - interval '365 days');
CREATE POLICY sys_expurgar ON geocodificacoes FOR DELETE TO nitrous_sys USING (consultado_em < now() - interval '365 days');

GRANT SELECT (id, status, created_at), DELETE ON importacoes TO nitrous_sys;
CREATE POLICY sys_expurgo_ler ON importacoes FOR SELECT TO nitrous_sys USING (status = 'mapeamento' AND created_at < now() - interval '30 days');
CREATE POLICY sys_expurgar ON importacoes FOR DELETE TO nitrous_sys USING (status = 'mapeamento' AND created_at < now() - interval '30 days');

GRANT SELECT (id, expira_em), DELETE ON telegram_codigos TO nitrous_sys;
CREATE POLICY sys_expurgo_ler ON telegram_codigos FOR SELECT TO nitrous_sys USING (expira_em < now() - interval '30 days');
CREATE POLICY sys_expurgar ON telegram_codigos FOR DELETE TO nitrous_sys USING (expira_em < now() - interval '30 days');

GRANT SELECT (id, expira_em), DELETE ON cliente_portal_links TO nitrous_sys;
CREATE POLICY sys_expurgo_ler ON cliente_portal_links FOR SELECT TO nitrous_sys USING (expira_em < now() - interval '180 days');
CREATE POLICY sys_expurgar ON cliente_portal_links FOR DELETE TO nitrous_sys USING (expira_em < now() - interval '180 days');

-- +goose Down
DROP POLICY sys_expurgar ON cliente_portal_links;
DROP POLICY sys_expurgo_ler ON cliente_portal_links;
REVOKE SELECT (id, expira_em), DELETE ON cliente_portal_links FROM nitrous_sys;
DROP POLICY sys_expurgar ON telegram_codigos;
DROP POLICY sys_expurgo_ler ON telegram_codigos;
REVOKE SELECT (id, expira_em), DELETE ON telegram_codigos FROM nitrous_sys;
REVOKE SELECT (id) ON mk_eventos FROM nitrous_sys;
DROP POLICY sys_expurgar ON importacoes;
DROP POLICY sys_expurgo_ler ON importacoes;
DROP POLICY sys_expurgar ON geocodificacoes;
DROP POLICY sys_expurgo_ler ON geocodificacoes;
DROP POLICY sys_expurgar ON integracoes_eventos;
DROP POLICY sys_expurgo_ler ON integracoes_eventos;
DROP POLICY sys_expurgar ON email_codigos;
DROP POLICY sys_expurgo_ler ON email_codigos;
DROP POLICY sys_expurgar ON senha_redefinicoes;
DROP POLICY sys_expurgo_ler ON senha_redefinicoes;
DROP POLICY sys_expurgar ON webhook_entregas;
DROP POLICY sys_expurgo_ler ON webhook_entregas;
DROP POLICY sys_expurgar ON oauth_tokens;
DROP POLICY sys_expurgar ON oauth_codigos;
DROP POLICY sys_expurgar ON refresh_tokens;
REVOKE DELETE ON importacoes, geocodificacoes, integracoes_eventos, email_codigos, senha_redefinicoes, webhook_entregas, oauth_tokens, oauth_codigos, refresh_tokens FROM nitrous_sys;
REVOKE SELECT (id, status, created_at) ON importacoes FROM nitrous_sys;
REVOKE SELECT (id, consultado_em) ON geocodificacoes FROM nitrous_sys;
REVOKE SELECT (id, em) ON integracoes_eventos FROM nitrous_sys;
REVOKE SELECT (id, expira_em) ON email_codigos FROM nitrous_sys;
REVOKE SELECT (id, expires_at) ON senha_redefinicoes FROM nitrous_sys;
REVOKE SELECT (id, estado, criado_em) ON webhook_entregas FROM nitrous_sys;
