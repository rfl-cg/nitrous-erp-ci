-- +goose Up
-- EST-08: lista de espera do produto («avisar quando chegar»). O vendedor anota que um cliente quer um produto que está sem saldo
-- na loja; quando o saldo da loja passa a cobrir a quantidade, o motor de tempo (platform/eventos) grava uma tarefa na Agenda do
-- vendedor e um aviso no sino, uma única vez (status «avisada»). Nada é enviado ao cliente: o vendedor liga ou usa o wa.me.
CREATE TABLE lista_espera_itens (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  cliente_id  uuid NOT NULL REFERENCES pessoas(id),
  item_id     uuid NOT NULL REFERENCES itens(id),
  loja_id     uuid NOT NULL REFERENCES lojas(id),
  pedido_id   uuid REFERENCES pedidos(id),                -- de onde a anotação saiu (linha do pedido), quando houve
  quantidade  numeric(14,3) NOT NULL CHECK (quantidade > 0),
  vendedor_id uuid NOT NULL REFERENCES users(id),          -- quem recebe a tarefa e o aviso
  status      text NOT NULL DEFAULT 'aberta' CHECK (status IN ('aberta', 'avisada', 'atendida', 'cancelada')),
  avisada_em  timestamptz,
  observacao  text NOT NULL DEFAULT '' CHECK (length(observacao) <= 500),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now()
);
-- o mesmo cliente não fica duas vezes esperando o mesmo produto na mesma loja
CREATE UNIQUE INDEX lista_espera_aberta_uq ON lista_espera_itens (tenant_id, cliente_id, item_id, loja_id) WHERE status = 'aberta';
CREATE INDEX lista_espera_item_idx ON lista_espera_itens (tenant_id, item_id, loja_id) WHERE status = 'aberta';
CREATE INDEX lista_espera_lista_idx ON lista_espera_itens (tenant_id, status, created_at DESC);
ALTER TABLE lista_espera_itens ENABLE ROW LEVEL SECURITY;
ALTER TABLE lista_espera_itens FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON lista_espera_itens USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- O motor de tempo não tem empresa de partida: o papel nitrous_sys só descobre quais empresas têm espera aberta (sem ler o conteúdo).
GRANT SELECT (tenant_id, status) ON lista_espera_itens TO nitrous_sys;
CREATE POLICY sys_abertas ON lista_espera_itens FOR SELECT TO nitrous_sys USING (status = 'aberta');

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE lista_espera_itens;
