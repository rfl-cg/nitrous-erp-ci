-- OE-19: alçada de compra e de pagamento. Por empresa (ou por loja) o dono define um valor: compra a partir dele só lança
-- estoque/financeiro, e conta a pagar a partir dele só é baixada, depois que quem tem a permissão alcada.aprovar aprova.
-- Sem regra (ou desligada) nada muda: o comportamento de sempre. A aprovação fica presa ao valor visto pelo aprovador.

-- +goose Up
CREATE TABLE alcada_regras (
  id             uuid PRIMARY KEY,
  tenant_id      uuid NOT NULL REFERENCES tenants(id),
  tipo           text NOT NULL CHECK (tipo IN ('compra', 'pagamento')),
  loja_id        uuid REFERENCES lojas(id),
  limite         numeric(14,2) NOT NULL CHECK (limite > 0),
  ativo          boolean NOT NULL DEFAULT true,
  por_id         uuid,
  por_nome       text NOT NULL DEFAULT '',
  atualizado_em  timestamptz NOT NULL DEFAULT now()
);
-- uma regra por tipo e loja; a da empresa toda (loja_id nulo) conta como uma loja à parte
CREATE UNIQUE INDEX alcada_regras_uq ON alcada_regras (tenant_id, tipo, coalesce(loja_id, '00000000-0000-0000-0000-000000000000'::uuid));

CREATE TABLE aprovacoes (
  id                uuid PRIMARY KEY,
  tenant_id         uuid NOT NULL REFERENCES tenants(id),
  loja_id           uuid NOT NULL REFERENCES lojas(id),
  tipo              text NOT NULL CHECK (tipo IN ('compra', 'pagamento')),
  alvo_id           uuid NOT NULL, -- compras.id ou lancamentos.id, conforme o tipo (conferido pelo service)
  alvo_numero       bigint,
  alvo_descricao    text NOT NULL DEFAULT '',
  valor             numeric(14,2) NOT NULL CHECK (valor >= 0),
  estado            text NOT NULL DEFAULT 'pendente' CHECK (estado IN ('pendente', 'aprovada', 'rejeitada', 'cancelada')),
  motivo_pedido     text,
  solicitante_id    uuid, -- quem pediu: o usuário ou a chave de API (vai na auditoria)
  solicitante_usuario_id uuid, -- a pessoa por trás do pedido (o usuário, o dono da chave de API ou o usuário do OAuth): é com ela que "quem pede não aprova" compara
  solicitante_nome  text NOT NULL DEFAULT '',
  solicitada_em     timestamptz NOT NULL DEFAULT now(),
  decisor_id        uuid,
  decisor_nome      text,
  decisao_motivo    text,
  decidida_em       timestamptz,
  consumida_em      timestamptz, -- quando a aprovação foi usada (compra lançada, conta quitada): depois disso vale pedir outra
  CHECK (estado <> 'rejeitada' OR length(btrim(coalesce(decisao_motivo, ''))) > 0)
);
CREATE UNIQUE INDEX aprovacoes_pendente_uq ON aprovacoes (tenant_id, tipo, alvo_id) WHERE estado = 'pendente';
CREATE INDEX aprovacoes_alvo_idx ON aprovacoes (tenant_id, tipo, alvo_id, solicitada_em DESC);
CREATE INDEX aprovacoes_lista_idx ON aprovacoes (tenant_id, estado, solicitada_em DESC);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['alcada_regras','aprovacoes'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

GRANT SELECT, INSERT, UPDATE, DELETE ON alcada_regras, aprovacoes TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE aprovacoes, alcada_regras;
