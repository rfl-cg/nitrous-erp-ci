-- +goose Up
-- CO-01: o «pedido vivo» da Conversa que opera o ERP. O pedido de verdade (um orçamento em `pedidos`) é criado e alterado pelo service
-- de vendas; esta tabela guarda só o estado da conversa em volta dele: quem está montando, o cliente e a condição escolhidos antes do
-- primeiro item existir, a pilha para «desfazer» e a escolha pendente (chips de ambiguidade).
CREATE TABLE ia_pedidos_vivos (
  id            uuid PRIMARY KEY,
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  usuario_id    uuid NOT NULL REFERENCES users(id),
  loja_id       uuid NOT NULL REFERENCES lojas(id),
  conversa_id   uuid REFERENCES ia_conversas(id) ON DELETE SET NULL,
  pedido_id     uuid REFERENCES pedidos(id) ON DELETE SET NULL,
  cliente_id    uuid REFERENCES pessoas(id),
  condicao_pagamento_id uuid REFERENCES condicoes_pagamento(id),
  estado        text NOT NULL DEFAULT 'aberto' CHECK (estado IN ('aberto', 'concluido', 'cancelado')),
  pilha         jsonb NOT NULL DEFAULT '[]',
  itens_soltos  jsonb NOT NULL DEFAULT '[]', -- itens falados antes do cliente: o orçamento só nasce com cliente
  pendente      jsonb,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ia_pedidos_vivos_usuario ON ia_pedidos_vivos (tenant_id, usuario_id, estado, updated_at DESC);
-- Uma pessoa tem no máximo um pedido vivo aberto: dois primeiros comandos ao mesmo tempo não criam dois.
CREATE UNIQUE INDEX ia_pedidos_vivos_um_aberto ON ia_pedidos_vivos (tenant_id, usuario_id) WHERE estado = 'aberto';
ALTER TABLE ia_pedidos_vivos ENABLE ROW LEVEL SECURITY;
ALTER TABLE ia_pedidos_vivos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON ia_pedidos_vivos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE ia_pedidos_vivos;
