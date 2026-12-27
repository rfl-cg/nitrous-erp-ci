-- +goose Up
-- Etapa 5 (X-05): emissão e eventos da NF-e e da NFC-e. Não altera a 0012 nem a 0013 (já aplicadas em outros ambientes).
-- O CHECK de status das notas continua com os mesmos valores: rascunho, autorizada, cancelada, rejeitada, denegada e inutilizada.

ALTER TABLE notas_fiscais
  ADD COLUMN cnf                 text,
  ADD COLUMN cstat               int,
  ADD COLUMN transmitindo_desde  timestamptz,
  ADD COLUMN emissao_incerta     boolean NOT NULL DEFAULT false,
  ADD COLUMN simulado            boolean NOT NULL DEFAULT false,
  ADD COLUMN cancelada_em        timestamptz,
  ADD COLUMN recibo              text,  -- nRec do lote recebido (cStat 103/105): a consulta do recibo confirma o resultado
  ADD COLUMN xml_enviado         text;  -- XML assinado na reserva do envio: remonta o nfeProc se a resposta se perder

-- Uma nota denegada ou inutilizada não impede gerar outra da mesma venda ou transferência (a cancelada já não impedia).
DROP INDEX notas_fiscais_pedido_ativo_uq;
CREATE UNIQUE INDEX notas_fiscais_pedido_ativo_uq
  ON notas_fiscais (tenant_id, pedido_id, modelo)
  WHERE pedido_id IS NOT NULL AND deleted_at IS NULL AND status NOT IN ('cancelada', 'denegada', 'inutilizada');
DROP INDEX notas_fiscais_transferencia_ativa_uq;
CREATE UNIQUE INDEX notas_fiscais_transferencia_ativa_uq
  ON notas_fiscais (tenant_id, transferencia_id)
  WHERE transferencia_id IS NOT NULL AND deleted_at IS NULL AND status NOT IN ('cancelada', 'denegada', 'inutilizada');

-- Eventos enviados à SEFAZ para uma nota: cancelamento e cartas de correção.
CREATE TABLE nota_eventos (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  nota_id     uuid NOT NULL REFERENCES notas_fiscais(id) ON DELETE CASCADE,
  tipo        text NOT NULL CHECK (tipo IN ('cancelamento', 'carta_correcao')),
  sequencia   int NOT NULL DEFAULT 1 CHECK (sequencia BETWEEN 1 AND 20),
  texto       text NOT NULL,
  status      text NOT NULL CHECK (status IN ('pendente', 'registrado', 'rejeitado')),
  cstat       int,
  motivo      text NOT NULL DEFAULT '',
  protocolo   text NOT NULL DEFAULT '',
  simulado    boolean NOT NULL DEFAULT false,
  xml         text,
  created_by  uuid,
  ator_nome   text NOT NULL DEFAULT '',
  created_at  timestamptz NOT NULL DEFAULT now()
);
-- A sequência só se repete se o evento anterior foi rejeitado. Uma carta "pendente" (enviada sem resposta confirmada) ocupa a sequência.
CREATE UNIQUE INDEX nota_eventos_sequencia_uq ON nota_eventos (nota_id, tipo, sequencia) WHERE status IN ('registrado', 'pendente');
CREATE INDEX nota_eventos_nota_idx ON nota_eventos (tenant_id, nota_id, created_at DESC);

-- Numeração informada à SEFAZ como não utilizada.
CREATE TABLE fiscal_inutilizacoes (
  id              uuid PRIMARY KEY,
  tenant_id       uuid NOT NULL REFERENCES tenants(id),
  loja_id         uuid NOT NULL REFERENCES lojas(id),
  modelo          smallint NOT NULL CHECK (modelo IN (55, 65)),
  serie           int NOT NULL CHECK (serie BETWEEN 0 AND 999),
  ano             smallint NOT NULL CHECK (ano BETWEEN 0 AND 99),
  numero_inicial  bigint NOT NULL CHECK (numero_inicial > 0),
  numero_final    bigint NOT NULL CHECK (numero_final >= numero_inicial),
  justificativa   text NOT NULL,
  status          text NOT NULL CHECK (status IN ('homologada', 'rejeitada')),
  cstat           int,
  motivo          text NOT NULL DEFAULT '',
  protocolo       text NOT NULL DEFAULT '',
  simulado        boolean NOT NULL DEFAULT false,
  xml             text,
  created_by      uuid,
  ator_nome       text NOT NULL DEFAULT '',
  created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX fiscal_inutilizacoes_lista_idx ON fiscal_inutilizacoes (tenant_id, loja_id, modelo, created_at DESC);

-- Envios (e-mail) do DANFE e do XML.
CREATE TABLE nota_envios (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  nota_id     uuid NOT NULL REFERENCES notas_fiscais(id) ON DELETE CASCADE,
  canal       text NOT NULL DEFAULT 'email',
  destino     text NOT NULL,
  assunto     text NOT NULL DEFAULT '',
  anexos      text[] NOT NULL DEFAULT '{}',
  status      text NOT NULL CHECK (status IN ('enviado', 'falhou')),
  erro        text NOT NULL DEFAULT '',
  ator_nome   text NOT NULL DEFAULT '',
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX nota_envios_nota_idx ON nota_envios (tenant_id, nota_id, created_at DESC);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['nota_eventos','fiscal_inutilizacoes','nota_envios'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE nota_envios, fiscal_inutilizacoes, nota_eventos CASCADE;
DROP INDEX notas_fiscais_pedido_ativo_uq;
CREATE UNIQUE INDEX notas_fiscais_pedido_ativo_uq
  ON notas_fiscais (tenant_id, pedido_id, modelo)
  WHERE pedido_id IS NOT NULL AND deleted_at IS NULL AND status <> 'cancelada';
DROP INDEX notas_fiscais_transferencia_ativa_uq;
CREATE UNIQUE INDEX notas_fiscais_transferencia_ativa_uq
  ON notas_fiscais (tenant_id, transferencia_id)
  WHERE transferencia_id IS NOT NULL AND deleted_at IS NULL AND status <> 'cancelada';
ALTER TABLE notas_fiscais DROP COLUMN xml_enviado, DROP COLUMN recibo, DROP COLUMN cancelada_em, DROP COLUMN simulado, DROP COLUMN emissao_incerta, DROP COLUMN transmitindo_desde, DROP COLUMN cstat, DROP COLUMN cnf;
