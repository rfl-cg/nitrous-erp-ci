-- PERM-07: medição de planos da rede de segurança em RLS (migration 1605). O que a medição responde:
--   (1) com a policy instalada e a variável ausente (o estado de toda empresa que não ligou), o plano e o custo ficam como sem a policy?
--   (2) com a variável de um vendedor (empresa que ligou), os planos ainda usam os índices por dono?
-- Uso (superusuário, num banco com volume, p.ex. o do teste de carga D-09; a transação é desfeita no fim e não altera nada):
--   psql "$URL_ADMIN" -v tenant=<uuid da empresa> -f scripts/perm07-planos.sql | tee /tmp/perm07-planos.txt
-- O vendedor medido é o que tem mais pedidos na empresa (\gset abaixo). Compare as seções 1 e 3: «rows=» estimado e real, «Buffers» e o nó de
-- varredura devem ser iguais (o primeiro termo da policy é IS DISTINCT FROM true de propósito, para a estimativa de linhas não encolher).
-- A seção 2 mostra o custo de quem ligou: esperado Bitmap OR/Index sobre (tenant_id, vendedor_id) em pedidos e pessoas; em lancamentos, a
-- subconsulta por linha (EXISTS em pedidos/pessoas) é o ponto a olhar.
\set ON_ERROR_STOP on
\pset pager off
\set QUIET on

BEGIN;
SELECT set_config('app.tenant_id', :'tenant', true);
-- o vendedor com mais pedidos, e o usuário dele
SELECT f.id AS func, f.user_id AS usr
  FROM funcionarios f JOIN pedidos p ON p.vendedor_id = f.id
 WHERE f.tenant_id = :'tenant' AND f.user_id IS NOT NULL
 GROUP BY f.id, f.user_id ORDER BY count(*) DESC LIMIT 1 \gset
\echo vendedor medido: :func (usuário :usr)
SELECT 'pedidos' AS tabela, count(*) AS linhas FROM pedidos WHERE tenant_id = :'tenant'
UNION ALL SELECT 'pessoas', count(*) FROM pessoas WHERE tenant_id = :'tenant'
UNION ALL SELECT 'lancamentos', count(*) FROM lancamentos WHERE tenant_id = :'tenant'
UNION ALL SELECT 'agenda_itens', count(*) FROM agenda_itens WHERE tenant_id = :'tenant';
ANALYZE pedidos; ANALYZE pessoas; ANALYZE lancamentos; ANALYZE agenda_itens;

\echo
\echo ===== 1. COM A POLICY, VARIÁVEL AUSENTE (a empresa que não ligou) =====
SET LOCAL ROLE nitrous_app;
\ir perm07-consultas.sql
RESET ROLE;

\echo
\echo ===== 2. COM A POLICY E A VARIÁVEL DO VENDEDOR (a empresa que ligou, nível «proprio») =====
SET LOCAL ROLE nitrous_app;
SELECT set_config('app.rede_pedidos', :'func' || '|' || :'usr', true) AS r1,
       set_config('app.rede_pessoas', :'func' || '|' || :'usr', true) AS r2,
       set_config('app.rede_lancamentos', :'func' || '|' || :'usr', true) AS r3,
       set_config('app.rede_agenda_itens', '|' || :'usr', true) AS r4 \gset
\ir perm07-consultas.sql
RESET ROLE;

\echo
\echo ===== 3. SEM A POLICY (o plano de antes da migration 1605: as policies são removidas só nesta transação) =====
SELECT set_config('app.rede_pedidos', '', true) AS r1, set_config('app.rede_pessoas', '', true) AS r2,
       set_config('app.rede_lancamentos', '', true) AS r3, set_config('app.rede_agenda_itens', '', true) AS r4 \gset
DROP POLICY escopo_rede ON pedidos;
DROP POLICY escopo_rede ON pessoas;
DROP POLICY escopo_rede ON lancamentos;
DROP POLICY escopo_rede ON agenda_itens;
SET LOCAL ROLE nitrous_app;
\ir perm07-consultas.sql
RESET ROLE;

ROLLBACK;
