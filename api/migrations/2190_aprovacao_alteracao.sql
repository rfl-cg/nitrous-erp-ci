-- +goose Up
SET LOCAL lock_timeout = '10s';

-- edicao-58: compra lançada ou venda concretizada que muda de fornecedor, cliente ou itens pede aprovação de novo. A gravação recusada
-- deixa aqui a alteração proposta (a impressão do documento como ficaria e como está), uma por pessoa e documento; o pedido de aprovação
-- feito depois é o dela. «hash_base» no pedido diz que ele é de uma alteração ainda não salva: vale enquanto o documento for o de antes.
-- «mudancas» é o que a alteração muda, linha a linha, para quem decide ver.
ALTER TABLE aprovacoes ADD COLUMN hash_base bytea, ADD COLUMN mudancas jsonb;

CREATE TABLE aprovacao_propostas (
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id) ON DELETE CASCADE,
  tipo        text NOT NULL CHECK (tipo IN ('compra','pagamento','venda')),
  alvo_id     uuid NOT NULL,
  usuario_id  uuid NOT NULL,
  loja_id     uuid NOT NULL REFERENCES lojas(id) ON DELETE CASCADE,
  numero      bigint,
  descricao   text NOT NULL,
  valor       numeric(14,2) NOT NULL,
  desconto    numeric(10,4) NOT NULL DEFAULT 0,
  hash_base   bytea NOT NULL,
  hash        bytea NOT NULL,
  partes      jsonb NOT NULL,
  mudancas    jsonb NOT NULL,
  criada_em   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, tipo, alvo_id, usuario_id)
);
ALTER TABLE aprovacao_propostas ENABLE ROW LEVEL SECURITY;
ALTER TABLE aprovacao_propostas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON aprovacao_propostas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
CREATE INDEX ON aprovacao_propostas (tenant_id, loja_id);

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE IF EXISTS aprovacao_propostas;
ALTER TABLE aprovacoes DROP COLUMN IF EXISTS hash_base, DROP COLUMN IF EXISTS mudancas;
