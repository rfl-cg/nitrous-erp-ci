-- SAAS-03: bloqueio dos serviços fora do plano. Nasce DESLIGADO (sem linha em plataforma_config = desligado): nada muda para ninguém até o
-- dono ativar no console. Só amplia o que app_liberacao_empresa() devolve: isenção de limites, a chave do bloqueio e o catálogo de serviços
-- ativos (o papel da aplicação não lê plataforma_config nem plataforma_servicos).
-- +goose Up

CREATE POLICY ler_bloqueio_servicos ON plataforma_config FOR SELECT TO CURRENT_USER USING (chave = 'bloqueio_servicos');
CREATE POLICY ler_servicos ON plataforma_servicos FOR SELECT TO CURRENT_USER USING (true);

DROP FUNCTION app_liberacao_empresa();
-- +goose StatementBegin
CREATE FUNCTION app_liberacao_empresa() RETURNS TABLE (situacao text, cobranca_status text, todos_servicos boolean, modulos text[], liberacoes jsonb,
  sem_limites boolean, bloqueio boolean, catalogo jsonb)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT t.situacao, t.cobranca_status, c.todos_servicos, c.modulos,
         coalesce((SELECT jsonb_agg(jsonb_build_object('servico', l.servico, 'origem', l.origem, 'ate', l.ate))
                   FROM plataforma_liberacoes l WHERE l.empresa_id = t.id AND l.revogado_em IS NULL), '[]'::jsonb),
         t.sem_limites,
         coalesce((SELECT g.valor::jsonb ->> 'ligado' = 'true' FROM plataforma_config g WHERE g.chave = 'bloqueio_servicos'), false),
         coalesce((SELECT jsonb_agg(jsonb_build_object('codigo', s.codigo, 'nome', s.nome, 'descricao', s.descricao, 'preco_mensal', s.preco_mensal::text)
                                    ORDER BY s.ordem, s.codigo)
                   FROM plataforma_servicos s WHERE s.ativo), '[]'::jsonb)
  FROM tenants t
  CROSS JOIN LATERAL app_contrato_empresa(t.id) c
  WHERE t.id = app_tenant()
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_liberacao_empresa() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_liberacao_empresa() TO nitrous_app, nitrous_sys;

-- +goose Down
DROP FUNCTION app_liberacao_empresa();
-- +goose StatementBegin
CREATE FUNCTION app_liberacao_empresa() RETURNS TABLE (situacao text, cobranca_status text, todos_servicos boolean, modulos text[], liberacoes jsonb)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT t.situacao, t.cobranca_status, c.todos_servicos, c.modulos,
         coalesce((SELECT jsonb_agg(jsonb_build_object('servico', l.servico, 'origem', l.origem, 'ate', l.ate))
                   FROM plataforma_liberacoes l WHERE l.empresa_id = t.id AND l.revogado_em IS NULL), '[]'::jsonb)
  FROM tenants t
  CROSS JOIN LATERAL app_contrato_empresa(t.id) c
  WHERE t.id = app_tenant()
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_liberacao_empresa() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_liberacao_empresa() TO nitrous_app, nitrous_sys;
DROP POLICY ler_servicos ON plataforma_servicos;
DROP POLICY ler_bloqueio_servicos ON plataforma_config;
