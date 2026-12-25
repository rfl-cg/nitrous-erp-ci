-- +goose Up
-- R-13: contexto de acesso na auditoria (IP e loja) e expurgo periódico.
-- ADD COLUMN com DEFAULT constante não reescreve a tabela (Postgres 11+). O audit_log ainda é pequeno antes da produção;
-- numa tabela grande, o índice sai com CREATE INDEX CONCURRENTLY e a FK entra NOT VALID, seguida de VALIDATE CONSTRAINT
-- (ver PENDENCIAS.md, R-13).
ALTER TABLE audit_log
  ADD COLUMN ip text NOT NULL DEFAULT '' CONSTRAINT audit_log_ip_valido CHECK (ip = '' OR ip::inet IS NOT NULL),
  ADD COLUMN loja_id uuid REFERENCES lojas(id);
CREATE INDEX audit_log_periodo_idx ON audit_log (tenant_id, created_at DESC, id);
-- Expurgo (entre empresas, por lotes): o que tem IP para apagar e o que é velho para excluir.
CREATE INDEX audit_log_ip_expurgo_idx ON audit_log (created_at) WHERE ip <> '';
CREATE INDEX audit_log_expurgo_idx ON audit_log (created_at);
SELECT app_fk_tenant();

-- O expurgo e a gravação dos acessos (login, logout, renovação) rodam sem empresa, como nitrous_sys: só o mínimo.
-- Leitura das colunas que o expurgo filtra; UPDATE só de ip e DELETE só de registros com mais de seis meses.
GRANT SELECT (id, entidade, created_at, ip) ON audit_log TO nitrous_sys;
GRANT UPDATE (ip) ON audit_log TO nitrous_sys;
GRANT DELETE ON audit_log TO nitrous_sys;
GRANT INSERT (id, tenant_id, entidade, entidade_id, acao, ator_tipo, ator_id, ator_nome, canal, dados, ip, loja_id) ON audit_log TO nitrous_sys;
CREATE POLICY sys_ler ON audit_log FOR SELECT TO nitrous_sys USING (true);
CREATE POLICY sys_inserir ON audit_log FOR INSERT TO nitrous_sys WITH CHECK (true);
CREATE POLICY sys_atualizar ON audit_log FOR UPDATE TO nitrous_sys USING (created_at < now() - interval '6 months') WITH CHECK (created_at < now() - interval '6 months');
CREATE POLICY sys_expurgar ON audit_log FOR DELETE TO nitrous_sys USING (created_at < now() - interval '6 months');

-- +goose Down
DROP POLICY sys_expurgar ON audit_log;
DROP POLICY sys_atualizar ON audit_log;
DROP POLICY sys_inserir ON audit_log;
DROP POLICY sys_ler ON audit_log;
REVOKE ALL ON audit_log FROM nitrous_sys;
DROP INDEX audit_log_expurgo_idx;
DROP INDEX audit_log_ip_expurgo_idx;
DROP INDEX audit_log_periodo_idx;
ALTER TABLE audit_log DROP COLUMN loja_id, DROP COLUMN ip;
