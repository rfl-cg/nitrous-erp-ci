-- +goose Up
-- CRM-G02: histórico da carteira. Um lote por «Transferir carteira» (de A para B, com o filtro usado e o que foi junto: oportunidades
-- abertas e a parte da meta do mês) e uma linha por cliente movido. Imutável: só acrescenta. A comissão dos pedidos já feitos NÃO muda
-- (decisão do Rafael, 02/12): o pedido guarda o vendedor de quem vendeu e a transferência nunca o toca.
-- «chave» é a chave de idempotência: repetir o mesmo pedido devolve o lote que já existe, sem mover nada de novo.
CREATE TABLE carteira_lotes (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  chave            text NOT NULL CHECK (length(chave) BETWEEN 1 AND 80),
  de_vendedor_id   uuid REFERENCES funcionarios(id),                  -- vazio = clientes que estavam sem vendedor
  para_vendedor_id uuid NOT NULL REFERENCES funcionarios(id),
  motivo           text NOT NULL DEFAULT '' CHECK (length(motivo) <= 300),
  filtro           jsonb NOT NULL DEFAULT '{}',
  clientes         integer NOT NULL DEFAULT 0 CHECK (clientes >= 0),
  oportunidades    integer NOT NULL DEFAULT 0 CHECK (oportunidades >= 0),
  meta_valor       numeric(14,2) NOT NULL DEFAULT 0 CHECK (meta_valor >= 0), -- quanto da meta de valor do mês passou de A para B
  criada_por       uuid,
  criada_em        timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, chave)
);
CREATE INDEX carteira_lotes_de_vendedor_id_fk_idx ON carteira_lotes (tenant_id, de_vendedor_id);
CREATE INDEX carteira_lotes_para_vendedor_id_fk_idx ON carteira_lotes (tenant_id, para_vendedor_id);
CREATE INDEX carteira_lotes_criada_em_idx ON carteira_lotes (tenant_id, criada_em DESC, id);

CREATE TABLE carteira_movimentos (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  lote_id          uuid NOT NULL REFERENCES carteira_lotes(id),
  pessoa_id        uuid NOT NULL REFERENCES pessoas(id),
  de_vendedor_id   uuid REFERENCES funcionarios(id),
  para_vendedor_id uuid REFERENCES funcionarios(id),
  motivo           text NOT NULL DEFAULT '' CHECK (length(motivo) <= 300),
  oportunidades    integer NOT NULL DEFAULT 0 CHECK (oportunidades >= 0),
  criada_por       uuid,
  criada_em        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX carteira_movimentos_lote_id_fk_idx ON carteira_movimentos (tenant_id, lote_id);
CREATE INDEX carteira_movimentos_pessoa_id_fk_idx ON carteira_movimentos (tenant_id, pessoa_id, criada_em DESC);
CREATE INDEX carteira_movimentos_de_vendedor_id_fk_idx ON carteira_movimentos (tenant_id, de_vendedor_id);
CREATE INDEX carteira_movimentos_para_vendedor_id_fk_idx ON carteira_movimentos (tenant_id, para_vendedor_id);

ALTER TABLE carteira_lotes ENABLE ROW LEVEL SECURITY;
ALTER TABLE carteira_lotes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON carteira_lotes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
ALTER TABLE carteira_movimentos ENABLE ROW LEVEL SECURITY;
ALTER TABLE carteira_movimentos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON carteira_movimentos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
-- histórico imutável: o aplicativo só acrescenta
REVOKE UPDATE, DELETE, TRUNCATE ON carteira_lotes FROM nitrous_app;
REVOKE UPDATE, DELETE, TRUNCATE ON carteira_movimentos FROM nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE carteira_movimentos;
DROP TABLE carteira_lotes;
