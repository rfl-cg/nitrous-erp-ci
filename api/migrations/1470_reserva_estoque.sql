-- OE-32: reserva de estoque (desligada por padrão, opção por loja em estoque_config.reserva_lojas). Renumerada de 0830 para 1470 ao entrar no lote 35.
-- `estoque_reservas` guarda a reserva ATUAL de cada documento (hoje, o pedido: orçamento aprovado ou venda ainda sem baixa) por produto e
-- loja; Disponível = saldo − soma das reservas. NÃO é movimento de saldo: o saldo (item_lojas.atual) só muda por movimento.Aplicar.
-- `estoque_reservas_historico` é o livro auditável: cada mudança de reserva (reservou, ajustou, liberou) com o motivo e quem fez.
-- `situacoes_pedido.reserva_estoque` diz que situação reserva (orçamento «aprovado», venda em aberto/andamento); cancelada e perdida não.

-- +goose Up
ALTER TABLE situacoes_pedido ADD COLUMN reserva_estoque boolean NOT NULL DEFAULT false;

-- Quem já usa as situações de fábrica ganha o padrão: orçamento que sugere venda (aprovado) e venda sem baixa nem financeiro e listada
-- (a «Cancelada» não aparece na listagem). Só vale quando a loja liga a reserva.
UPDATE situacoes_pedido SET reserva_estoque = true
 WHERE (etapa = 'orcamento' AND sugere_venda_id IS NOT NULL)
    OR (etapa = 'venda' AND NOT lanca_estoque AND NOT lanca_financeiro AND exibir_listagem AND NOT cancela);

CREATE TABLE estoque_reservas (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id     uuid NOT NULL REFERENCES lojas(id),
  item_id     uuid NOT NULL REFERENCES itens(id),
  doc_tipo    text NOT NULL CHECK (doc_tipo IN ('pedido')),
  doc_id      uuid NOT NULL,
  quantidade  numeric(14,3) NOT NULL CHECK (quantidade > 0),
  expira_em   date,  -- orçamento com validade: depois deste dia a reserva deixa de valer (a linha some na próxima gravação do documento)
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, doc_tipo, doc_id, item_id)
);
CREATE INDEX estoque_reservas_item ON estoque_reservas (tenant_id, item_id, loja_id);
CREATE INDEX estoque_reservas_loja ON estoque_reservas (tenant_id, loja_id); -- FK composta (tenant_id, loja_id) com índice (arquitetura)
ALTER TABLE estoque_reservas ENABLE ROW LEVEL SECURITY;
ALTER TABLE estoque_reservas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON estoque_reservas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON estoque_reservas TO nitrous_app;

CREATE TABLE estoque_reservas_historico (
  id              uuid PRIMARY KEY,
  tenant_id       uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id         uuid NOT NULL REFERENCES lojas(id),
  item_id         uuid NOT NULL REFERENCES itens(id),
  doc_tipo        text NOT NULL CHECK (doc_tipo IN ('pedido')),
  doc_id          uuid NOT NULL,
  doc_numero      bigint,
  delta           numeric(14,3) NOT NULL CHECK (delta <> 0),
  reservado_apos  numeric(14,3) NOT NULL,
  motivo          text NOT NULL,
  ator_id         uuid,
  ator_nome       text,
  created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX estoque_reservas_hist_item ON estoque_reservas_historico (tenant_id, item_id, loja_id, created_at DESC);
CREATE INDEX estoque_reservas_hist_doc ON estoque_reservas_historico (tenant_id, doc_tipo, doc_id);
CREATE INDEX estoque_reservas_hist_loja ON estoque_reservas_historico (tenant_id, loja_id);
ALTER TABLE estoque_reservas_historico ENABLE ROW LEVEL SECURITY;
ALTER TABLE estoque_reservas_historico FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON estoque_reservas_historico USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT ON estoque_reservas_historico TO nitrous_app;

-- Empresa nova: a semente atual (0008 com o envoltório da 1120, que já usa o nome app_seed_vendas_base) segue como está; este
-- envoltório só marca as situações de fábrica que reservam, e só na empresa que ainda não tinha situações.
ALTER FUNCTION app_seed_vendas(uuid) RENAME TO app_seed_vendas_sem_reserva;
-- +goose StatementBegin
CREATE FUNCTION app_seed_vendas(t uuid) RETURNS void LANGUAGE plpgsql AS $$
DECLARE nova boolean;
BEGIN
  nova := NOT EXISTS (SELECT 1 FROM situacoes_pedido WHERE tenant_id = t);
  PERFORM app_seed_vendas_sem_reserva(t);
  IF nova THEN
    UPDATE situacoes_pedido SET reserva_estoque = true
     WHERE tenant_id = t AND ((etapa = 'orcamento' AND sugere_venda_id IS NOT NULL)
        OR (etapa = 'venda' AND NOT lanca_estoque AND NOT lanca_financeiro AND exibir_listagem AND NOT cancela));
  END IF;
END $$;
-- +goose StatementEnd

SELECT app_fk_tenant();

-- +goose Down
DROP FUNCTION app_seed_vendas(uuid);
ALTER FUNCTION app_seed_vendas_sem_reserva(uuid) RENAME TO app_seed_vendas;
DROP TABLE estoque_reservas_historico, estoque_reservas;
ALTER TABLE situacoes_pedido DROP COLUMN reserva_estoque;
