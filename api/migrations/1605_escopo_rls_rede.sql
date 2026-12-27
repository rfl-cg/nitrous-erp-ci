-- +goose Up
-- PERM-07 (Permissões v2, docs/modulos/permissoes-v2.md §7.3 e §9): rede de segurança em RLS para o escopo de registro. O escopo continua sendo
-- imposto no service (acesso.Escopo); esta rede só pega a consulta nova que esqueceu o filtro. O número é 1605 (a especificação diz 0605: a
-- faixa 06xx da v2 foi deslocada para 16xx no porte para o lote 39).
--
-- Como funciona:
--   * Uma policy RESTRICTIVE (soma-se à tenant_isolation, nunca a substitui) por tabela: pedidos, pessoas, lancamentos e agenda_itens.
--   * Ela só vale para o papel nitrous_app. O nitrous_sys (SysTx), o superusuário das migrations e os gatilhos SECURITY DEFINER do resumo (D-10)
--     não passam por ela. Rotina, link público e agendador usam o nitrous_app sem a variável: ficam como hoje.
--   * A variável é `app.rede_<tabela>`, definida por set_config(..., true) (só na transação) pelo acesso.Escopo, e SÓ quando a empresa ligou
--     acesso_config.rede_rls, o módulo está em «ativo» e o nível da pessoa naquele domínio corta por dono. Formato: `funcionarios|usuarios`, duas listas
--     de uuid separadas por vírgula (uma delas pode ser vazia; «|» sozinho = nenhum dono, nada passa). Ausente ou vazia = neutra.
--   * Policy FOR SELECT: vale para ler, e o Postgres também a aplica ao UPDATE/DELETE que lê colunas da linha. O INSERT não é cortado.
--
-- Custo com a variável ausente (o caso de toda empresa que não ligou): o primeiro termo do OR é uma subconsulta sem correlação, avaliada uma vez
-- por consulta (InitPlan), e o OR para nele. O termo é `IS DISTINCT FROM true` de propósito: o planejador estima 1 - eqsel (~0,995) em vez de
-- ~0,005 do `IS NULL`, então a estimativa de linhas das telas não encolhe para quem não ligou. Medição em scripts/perm07-planos.sql.

-- A empresa não escolhe tabela a tabela: a variável só é definida para as tabelas cujo domínio está restrito.
-- «ativa» é o primeiro termo de cada policy; «ids» devolve uma das duas listas (1 = funcionários, 2 = usuários).
-- +goose StatementBegin
CREATE FUNCTION app_rede_ativa(tabela text) RETURNS boolean LANGUAGE sql STABLE PARALLEL SAFE AS $$
  SELECT coalesce(current_setting('app.rede_' || tabela, true), '') <> ''
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION app_rede_ids(tabela text, parte integer) RETURNS uuid[] LANGUAGE sql STABLE PARALLEL SAFE AS $$
  SELECT string_to_array(nullif(split_part(current_setting('app.rede_' || tabela, true), '|', parte), ''), ',')::uuid[]
$$;
-- +goose StatementEnd

-- Pedidos (orçamento e venda): o vendedor do pedido, ou quem o lançou (a mesma regra de acesso/donos.go: donoPedido).
CREATE POLICY escopo_rede ON pedidos AS RESTRICTIVE FOR SELECT TO nitrous_app
USING (
  (SELECT app_rede_ativa('pedidos')) IS DISTINCT FROM true
  OR vendedor_id = ANY ((SELECT app_rede_ids('pedidos', 1))::uuid[])
  OR created_by = ANY ((SELECT app_rede_ids('pedidos', 2))::uuid[])
);

-- Clientes: a carteira (vendedor_id) ou quem cadastrou. Fornecedor e transportadora não têm dono de vendedor e passam.
CREATE POLICY escopo_rede ON pessoas AS RESTRICTIVE FOR SELECT TO nitrous_app
USING (
  (SELECT app_rede_ativa('pessoas')) IS DISTINCT FROM true
  OR papel <> 'cliente'
  OR vendedor_id = ANY ((SELECT app_rede_ids('pessoas', 1))::uuid[])
  OR created_by = ANY ((SELECT app_rede_ids('pessoas', 2))::uuid[])
);

-- Contas a receber (a regra de donos[DomReceber]): quem lançou; de venda, o dono do pedido; sem origem de venda, a carteira do cliente.
-- Contas a pagar não têm dono de vendedor e passam. As subconsultas ficam DENTRO de funções plpgsql (nunca expandidas na consulta): uma
-- subconsulta correlacionada escrita na policy vira SubPlan, e o planejador soma o custo dele a CADA linha lida, mesmo com o OR parando no
-- primeiro termo; isso mudaria os planos de lancamentos (a tabela mais lida do financeiro) para toda empresa, ligada ou não (regra 11).
-- Com COST 1 a chamada custa o de um operador. Ela só roda com a variável ativa. As tabelas lidas por dentro seguem as próprias policies.
-- +goose StatementBegin
CREATE FUNCTION app_rede_dono_lancamento(p_origem text, p_origem_id uuid, p_pessoa_id uuid, p_created_by uuid) RETURNS boolean
LANGUAGE plpgsql STABLE PARALLEL SAFE COST 1 AS $$
DECLARE
  v_funcs uuid[] := app_rede_ids('lancamentos', 1);
  v_users uuid[] := app_rede_ids('lancamentos', 2);
BEGIN
  IF p_created_by = ANY (v_users) THEN RETURN true; END IF;
  IF p_origem = 'venda' AND p_origem_id IS NOT NULL THEN
    RETURN EXISTS (SELECT 1 FROM pedidos o WHERE o.id = p_origem_id AND (o.vendedor_id = ANY (v_funcs) OR o.created_by = ANY (v_users)));
  END IF;
  RETURN EXISTS (SELECT 1 FROM pessoas c WHERE c.id = p_pessoa_id AND c.vendedor_id = ANY (v_funcs));
END
$$;
-- +goose StatementEnd

CREATE POLICY escopo_rede ON lancamentos AS RESTRICTIVE FOR SELECT TO nitrous_app
USING (
  (SELECT app_rede_ativa('lancamentos')) IS DISTINCT FROM true
  OR tipo <> 'receber'
  OR app_rede_dono_lancamento(origem, origem_id, pessoa_id, created_by)
);

-- Agenda: o dono do item (agenda_itens.dono_id = users.id) ou quem participa dele (a subconsulta também fica numa função plpgsql, pelo mesmo motivo). A lista de funcionários não é usada. O acesso.Escopo só define
-- a variável quando o domínio «agenda» tiver dono declarado (PERM-06); até lá a policy fica neutra.
-- +goose StatementBegin
CREATE FUNCTION app_rede_participa_agenda(p_item uuid) RETURNS boolean LANGUAGE plpgsql STABLE PARALLEL SAFE COST 1 AS $$
BEGIN
  RETURN EXISTS (SELECT 1 FROM agenda_participantes ap WHERE ap.item_id = p_item AND ap.user_id = ANY (app_rede_ids('agenda_itens', 2)));
END
$$;
-- +goose StatementEnd
CREATE POLICY escopo_rede ON agenda_itens AS RESTRICTIVE FOR SELECT TO nitrous_app
USING (
  (SELECT app_rede_ativa('agenda_itens')) IS DISTINCT FROM true
  OR dono_id = ANY ((SELECT app_rede_ids('agenda_itens', 2))::uuid[])
  OR app_rede_participa_agenda(id)
);

-- A consulta de sessão (nitrous_sys, antes de existir empresa) passa a ler também a chave que liga a rede.
GRANT SELECT (rede_rls) ON acesso_config TO nitrous_sys;

-- +goose Down
REVOKE SELECT (rede_rls) ON acesso_config FROM nitrous_sys;
DROP POLICY escopo_rede ON agenda_itens;
DROP POLICY escopo_rede ON lancamentos;
DROP POLICY escopo_rede ON pessoas;
DROP POLICY escopo_rede ON pedidos;
DROP FUNCTION app_rede_participa_agenda(uuid);
DROP FUNCTION app_rede_dono_lancamento(text, uuid, uuid, uuid);
DROP FUNCTION app_rede_ids(text, integer);
DROP FUNCTION app_rede_ativa(text);
