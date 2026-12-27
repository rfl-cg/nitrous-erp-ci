-- CON-04: privacidade (LGPD) dos canais de venda. A Nuvemshop exige tratar três avisos antes de o aplicativo ser publicado: customers/redact
-- (anonimizar o comprador), customers/data_request (entregar os dados que guardamos dele ao lojista) e store/redact (apagar os dados da loja
-- depois da desinstalação). Estes avisos chegam DEPOIS de a conta estar desconectada, então o trabalhador precisa enxergá-los mesmo assim.
-- +goose Up

-- Pedidos de dados dos consumidores (customers/data_request): o pacote gerado fica aqui até alguém da empresa entregá-lo ao consumidor.
-- Só a exportação do que guardamos; nunca token nem segredo. Fica guardada por 90 dias depois de entregue (o expurgo cuida).
CREATE TABLE mkt_privacidade (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  conta_id         uuid NOT NULL REFERENCES mkt_contas(id) ON DELETE CASCADE,
  ext_solicitacao_id text NOT NULL,
  ext_cliente_id   text NOT NULL DEFAULT '',
  dados            jsonb NOT NULL,
  criado_em        timestamptz NOT NULL DEFAULT now(),
  entregue_em      timestamptz,
  UNIQUE (conta_id, ext_solicitacao_id)
);
CREATE INDEX mkt_privacidade_conta ON mkt_privacidade (tenant_id, criado_em DESC);
ALTER TABLE mkt_privacidade ENABLE ROW LEVEL SECURITY;
ALTER TABLE mkt_privacidade FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mkt_privacidade USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
SELECT app_fk_tenant();

-- Todas as contas (qualquer situação, de qualquer empresa) que já foram da loja do canal: o aviso de privacidade vale para quem teve a loja.
-- +goose StatementBegin
CREATE FUNCTION app_mkt_contas_por_ext_historico(p_canal text, p_ext text) RETURNS TABLE (o_tenant uuid, o_conta uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT c.tenant_id, c.id FROM mkt_contas c WHERE c.canal = p_canal AND c.ext_conta_id = p_ext
$$;
-- +goose StatementEnd

-- O trabalho vencido agora inclui os avisos de privacidade de contas já desconectadas.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_mkt_trabalho_vencido(p_limite int) RETURNS TABLE (o_tenant uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT t FROM (
    SELECT a.tenant_id AS t, min(a.proxima_em) AS m FROM mkt_avisos a JOIN mkt_contas c ON c.id = a.conta_id AND (c.situacao = 'conectada' OR a.topico LIKE 'privacidade\_%')
      WHERE (a.estado = 'pendente' AND a.proxima_em <= now()) OR (a.estado = 'reservado' AND a.reservado_ate < now()) GROUP BY a.tenant_id
    UNION ALL
    SELECT j.tenant_id, min(j.proxima_em) FROM mkt_jobs j JOIN mkt_contas c ON c.id = j.conta_id AND c.situacao = 'conectada'
      WHERE (j.estado = 'pendente' AND j.proxima_em <= now()) OR (j.estado = 'reservado' AND j.reservado_ate < now()) GROUP BY j.tenant_id
    UNION ALL
    SELECT c.tenant_id, min(coalesce(c.ultima_sync_em, 'epoch')) FROM mkt_contas c
      WHERE c.situacao = 'conectada'
        AND coalesce(c.ultima_sync_em, 'epoch') + make_interval(mins => greatest(coalesce(CASE WHEN c.config->>'sync_min' ~ '^[0-9]{1,4}$' THEN (c.config->>'sync_min')::int END, 15), 1)) <= now()
      GROUP BY c.tenant_id
  ) x GROUP BY t ORDER BY min(m) LIMIT greatest(p_limite, 1)
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION app_mkt_contas_por_ext_historico(text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_mkt_contas_por_ext_historico(text, text) TO nitrous_sys;

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_mkt_trabalho_vencido(p_limite int) RETURNS TABLE (o_tenant uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT t FROM (
    SELECT a.tenant_id AS t, min(a.proxima_em) AS m FROM mkt_avisos a JOIN mkt_contas c ON c.id = a.conta_id AND c.situacao = 'conectada'
      WHERE (a.estado = 'pendente' AND a.proxima_em <= now()) OR (a.estado = 'reservado' AND a.reservado_ate < now()) GROUP BY a.tenant_id
    UNION ALL
    SELECT j.tenant_id, min(j.proxima_em) FROM mkt_jobs j JOIN mkt_contas c ON c.id = j.conta_id AND c.situacao = 'conectada'
      WHERE (j.estado = 'pendente' AND j.proxima_em <= now()) OR (j.estado = 'reservado' AND j.reservado_ate < now()) GROUP BY j.tenant_id
    UNION ALL
    SELECT c.tenant_id, min(coalesce(c.ultima_sync_em, 'epoch')) FROM mkt_contas c
      WHERE c.situacao = 'conectada'
        AND coalesce(c.ultima_sync_em, 'epoch') + make_interval(mins => greatest(coalesce(CASE WHEN c.config->>'sync_min' ~ '^[0-9]{1,4}$' THEN (c.config->>'sync_min')::int END, 15), 1)) <= now()
      GROUP BY c.tenant_id
  ) x GROUP BY t ORDER BY min(m) LIMIT greatest(p_limite, 1)
$$;
-- +goose StatementEnd
DROP FUNCTION app_mkt_contas_por_ext_historico(text, text);
DROP TABLE mkt_privacidade;
