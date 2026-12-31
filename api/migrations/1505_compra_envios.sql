-- COM-01: envio do pedido de compra ao fornecedor (PDF por e-mail ou WhatsApp, com link público de confirmação opcional).
-- `compra_envios` registra cada envio (canal, destinatário, estado) e o que o fornecedor fez com o link: quando abriu e quando confirmou.
-- O link guarda só o hash (sha256) do token: quem lê o banco não consegue abrir o pedido. Vence em `expira_em` e pode ser revogado.
-- `chave` dá a idempotência: o mesmo pedido (mesma versão da compra), canal e destinatário não sai duas vezes.

-- +goose Up
CREATE TABLE compra_envios (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  compra_id        uuid NOT NULL REFERENCES compras(id),
  canal            text NOT NULL CHECK (canal IN ('email','whatsapp')),
  destinatario     text NOT NULL CHECK (char_length(destinatario) BETWEEN 3 AND 200),
  estado           text NOT NULL DEFAULT 'pendente' CHECK (estado IN ('pendente','enviado','na_fila','falhou','bloqueado')),
  erro             text NOT NULL DEFAULT '' CHECK (char_length(erro) <= 500),
  chave            text NOT NULL CHECK (char_length(chave) = 64),
  compra_versao    timestamptz NOT NULL DEFAULT now(), -- `updated_at` da compra no envio: conteúdo diferente revoga os links antigos
  com_link         boolean NOT NULL DEFAULT true,
  token_hash       text CHECK (token_hash IS NULL OR char_length(token_hash) = 64),
  expira_em        timestamptz,
  revogado_em      timestamptz,
  prazo_entrega    date,
  mensagem         text NOT NULL DEFAULT '' CHECK (char_length(mensagem) <= 1000),
  enviado_por      text NOT NULL DEFAULT '',
  enviado_em       timestamptz,
  aberto_em        timestamptz,
  aberturas        integer NOT NULL DEFAULT 0,
  confirmado_em    timestamptz,
  previsao_entrega date,
  confirmacao_obs  text NOT NULL DEFAULT '' CHECK (char_length(confirmacao_obs) <= 1000),
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, compra_id, chave)
);
CREATE UNIQUE INDEX compra_envios_token ON compra_envios (token_hash) WHERE token_hash IS NOT NULL;
CREATE INDEX compra_envios_compra ON compra_envios (tenant_id, compra_id, created_at DESC);
CREATE TRIGGER compra_envios_updated_at BEFORE UPDATE ON compra_envios FOR EACH ROW EXECUTE FUNCTION app_toca_updated_at();
ALTER TABLE compra_envios ENABLE ROW LEVEL SECURITY;
ALTER TABLE compra_envios FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON compra_envios USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON compra_envios TO nitrous_app;

-- O fornecedor não tem login: o hash do token identifica a empresa e o envio. Token errado, vencido, revogado ou de compra
-- excluída devolve o mesmo vazio (a tela responde 404 igual nos quatro casos, sem revelar que o link existiu).
-- +goose StatementBegin
CREATE FUNCTION app_link_pedido_compra(p_hash text) RETURNS TABLE (tenant_id uuid, id uuid, nome text)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  IF p_hash IS NULL OR char_length(p_hash) <> 64 THEN RETURN; END IF;
  RETURN QUERY SELECT e.tenant_id, e.id, p.nome FROM compra_envios e
    JOIN compras c ON c.id = e.compra_id JOIN pessoas p ON p.id = c.fornecedor_id
    JOIN situacoes_compra s ON s.id = c.situacao_id
    WHERE s.nome NOT ILIKE 'cancelad%' AND e.token_hash = p_hash AND e.revogado_em IS NULL AND e.expira_em > now() AND c.deleted_at IS NULL;
END $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_link_pedido_compra(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_link_pedido_compra(text) TO nitrous_sys;

SELECT app_fk_tenant();

-- +goose Down
REVOKE ALL ON FUNCTION app_link_pedido_compra(text) FROM nitrous_sys;
DROP FUNCTION app_link_pedido_compra(text);
DROP TABLE compra_envios;
