-- +goose Up
-- NPS-01: pesquisa de satisfação pós-venda. Dias depois de a venda ser entregue ou paga, o cliente que consentiu receber e-mails
-- recebe um link público com uma pergunta (0 a 10) e um comentário opcional. A função diária de tempo (platform/eventos) publica
-- «satisfacao.devida»; o consumidor cria a pesquisa (aqui) e manda o e-mail. Desligado por padrão.

-- Configuração da empresa: liga/desliga, quantos dias depois e a validade do link. Sem linha = desligado.
CREATE TABLE satisfacao_config (
  tenant_id     uuid PRIMARY KEY DEFAULT app_tenant() REFERENCES tenants(id),
  ativo         boolean NOT NULL DEFAULT false,
  dias_apos     int NOT NULL DEFAULT 3 CHECK (dias_apos BETWEEN 1 AND 60),
  validade_dias int NOT NULL DEFAULT 30 CHECK (validade_dias BETWEEN 7 AND 90),
  updated_at    timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE satisfacao_config ENABLE ROW LEVEL SECURITY;
ALTER TABLE satisfacao_config FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON satisfacao_config USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- Filtro de lojas: sem linhas = todas as lojas; com linhas = só estas.
CREATE TABLE satisfacao_config_lojas (
  tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id   uuid NOT NULL REFERENCES lojas(id) ON DELETE CASCADE,
  PRIMARY KEY (loja_id)
);
ALTER TABLE satisfacao_config_lojas ENABLE ROW LEVEL SECURITY;
ALTER TABLE satisfacao_config_lojas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON satisfacao_config_lojas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- Uma pesquisa por venda. O token só existe no e-mail: aqui fica o hash (SHA-256). Uma resposta por pesquisa.
CREATE TABLE pesquisas_satisfacao (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  pedido_id     uuid NOT NULL REFERENCES pedidos(id),
  loja_id       uuid NOT NULL REFERENCES lojas(id),
  cliente_id    uuid NOT NULL REFERENCES pessoas(id),
  vendedor_id   uuid REFERENCES funcionarios(id),
  token_hash    bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
  estado        text NOT NULL DEFAULT 'pendente' CHECK (estado IN ('pendente', 'enviada', 'respondida', 'ignorada')),
  motivo        text NOT NULL DEFAULT '',
  nota          smallint CHECK (nota BETWEEN 0 AND 10),
  comentario    text NOT NULL DEFAULT '' CHECK (char_length(comentario) <= 1000),
  expira_em     timestamptz NOT NULL,
  enviada_em    timestamptz,
  respondida_em timestamptz,
  created_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, pedido_id),
  CHECK ((estado = 'respondida') = (nota IS NOT NULL))
);
CREATE INDEX pesquisas_satisfacao_resposta ON pesquisas_satisfacao (tenant_id, respondida_em) WHERE estado = 'respondida';
CREATE INDEX pesquisas_satisfacao_cliente ON pesquisas_satisfacao (tenant_id, cliente_id, created_at DESC);
CREATE INDEX pesquisas_satisfacao_loja ON pesquisas_satisfacao (tenant_id, loja_id);
CREATE INDEX pesquisas_satisfacao_vendedor ON pesquisas_satisfacao (tenant_id, vendedor_id) WHERE vendedor_id IS NOT NULL;
ALTER TABLE pesquisas_satisfacao ENABLE ROW LEVEL SECURITY;
ALTER TABLE pesquisas_satisfacao FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pesquisas_satisfacao USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- O link público não tem login: o hash do token acha a empresa e a pesquisa (como app_link_cotacao). Só a pesquisa dentro da
-- validade; link errado e link vencido dão o mesmo resultado (nenhuma linha).
-- +goose StatementBegin
CREATE FUNCTION app_link_pesquisa(p_hash bytea) RETURNS TABLE (tenant_id uuid, id uuid)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  IF p_hash IS NULL OR octet_length(p_hash) <> 32 THEN RETURN; END IF;
  RETURN QUERY SELECT s.tenant_id, s.id FROM pesquisas_satisfacao s
    WHERE s.token_hash = p_hash AND s.estado IN ('enviada', 'respondida') AND s.expira_em > now();
END $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_link_pesquisa(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_link_pesquisa(bytea) TO nitrous_sys;

-- +goose Down
REVOKE ALL ON FUNCTION app_link_pesquisa(bytea) FROM nitrous_sys;
DROP FUNCTION app_link_pesquisa(bytea);
DROP TABLE pesquisas_satisfacao;
DROP TABLE satisfacao_config_lojas;
DROP TABLE satisfacao_config;
