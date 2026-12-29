-- +goose Up
-- CRM-G12: «cliente abriu a proposta». O link público do orçamento (V-03) registra uma linha por SESSÃO do visitante (idempotente:
-- a mesma sessão que reabre a página só atualiza `ultima_em`). Nada de IP completo: só o prefixo (/24 no IPv4, /48 no IPv6).
-- `sessao` guarda o SHA-256 do identificador aleatório que o navegador gerou, nunca o identificador em si.
-- `link_nao_rastrear` (por documento): o vendedor desliga o rastreio e o link deixa de registrar qualquer abertura.

ALTER TABLE pedidos ADD COLUMN link_nao_rastrear boolean NOT NULL DEFAULT false;

CREATE TABLE pedido_aberturas (
  id           uuid PRIMARY KEY,
  tenant_id    uuid NOT NULL REFERENCES tenants(id),
  pedido_id    uuid NOT NULL REFERENCES pedidos(id) ON DELETE CASCADE,
  sessao       text NOT NULL CHECK (length(sessao) = 64),
  primeira_em  timestamptz NOT NULL DEFAULT now(),
  ultima_em    timestamptz NOT NULL DEFAULT now(),
  ip_aprox     text NOT NULL DEFAULT '',
  dispositivo  text NOT NULL DEFAULT '' CHECK (dispositivo IN ('', 'computador', 'celular', 'tablet')),
  UNIQUE (pedido_id, sessao)
);
CREATE INDEX pedido_aberturas_pedido_idx ON pedido_aberturas (tenant_id, pedido_id, primeira_em);

ALTER TABLE pedido_aberturas ENABLE ROW LEVEL SECURITY;
ALTER TABLE pedido_aberturas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pedido_aberturas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE pedido_aberturas;
ALTER TABLE pedidos DROP COLUMN link_nao_rastrear;
