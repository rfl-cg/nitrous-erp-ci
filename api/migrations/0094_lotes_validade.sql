-- +goose Up
-- OE-26: lote e validade, opcionais por produto (série fica para depois). O produto que controla lote guarda o saldo por
-- lote e por loja (item_lote_lojas), que sempre soma o saldo da loja em item_lojas; cada movimento de estoque lembra de que
-- lotes mexeu (estoque_movimento_lotes), e o estorno e a devolução devolvem ao mesmo lote. Quem não controla lote não muda em nada.

-- Como o produto trata o lote: avisar quantos dias antes de vencer, saída FEFO (vence primeiro) ou FIFO (chegou primeiro),
-- o que fazer ao vender lote vencido e se a entrada exige validade.
ALTER TABLE itens
  ADD COLUMN controla_lote             boolean NOT NULL DEFAULT false,
  ADD COLUMN lote_alerta_dias          integer NOT NULL DEFAULT 30 CHECK (lote_alerta_dias BETWEEN 0 AND 3650),
  ADD COLUMN lote_saida                text    NOT NULL DEFAULT 'fefo' CHECK (lote_saida IN ('fefo', 'fifo')),
  ADD COLUMN lote_vencido              text    NOT NULL DEFAULT 'bloquear' CHECK (lote_vencido IN ('bloquear', 'avisar')),
  ADD COLUMN lote_validade_obrigatoria boolean NOT NULL DEFAULT true;

-- Um lote é do produto (o código vale por produto); o saldo é por loja.
CREATE TABLE item_lotes (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  item_id     uuid NOT NULL REFERENCES itens(id),
  codigo      text NOT NULL CHECK (length(codigo) BETWEEN 1 AND 40),
  fabricacao  date,
  validade    date,
  created_at  timestamptz NOT NULL DEFAULT clock_timestamp(),
  UNIQUE (tenant_id, item_id, codigo),
  CHECK (fabricacao IS NULL OR validade IS NULL OR validade >= fabricacao)
);
CREATE INDEX item_lotes_item_idx ON item_lotes (tenant_id, item_id);
CREATE INDEX item_lotes_validade_idx ON item_lotes (tenant_id, validade) WHERE validade IS NOT NULL;

CREATE TABLE item_lote_lojas (
  tenant_id  uuid NOT NULL REFERENCES tenants(id),
  lote_id    uuid NOT NULL REFERENCES item_lotes(id) ON DELETE CASCADE,
  loja_id    uuid NOT NULL REFERENCES lojas(id),
  atual      numeric(14,3) NOT NULL DEFAULT 0,
  PRIMARY KEY (lote_id, loja_id)
);
CREATE INDEX item_lote_lojas_loja_idx ON item_lote_lojas (tenant_id, loja_id) WHERE atual <> 0;

-- O saldo de um lote nunca fica negativo ao fim da transação. Uma saída que devolve o que acabou de entrar (estorno de compra
-- seguido da entrada refeita) pode passar por zero no meio; quem fica negativo no commit é recusado.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_lote_negativo() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.atual < 0 THEN
    RAISE EXCEPTION 'O saldo de um lote não pode ficar negativo.' USING ERRCODE = '23514';
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE CONSTRAINT TRIGGER item_lote_lojas_negativo AFTER INSERT OR UPDATE ON item_lote_lojas
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION app_lote_negativo();

-- De que lotes cada movimento de estoque mexeu. doc_id é o documento de origem (compra, venda), e ref_id uma parte dele (o
-- recebimento): com eles o estorno e a devolução sabem a que lote voltar sem depender do cadastro de hoje.
CREATE TABLE estoque_movimento_lotes (
  tenant_id    uuid NOT NULL REFERENCES tenants(id),
  movimento_id uuid NOT NULL REFERENCES estoque_movimentos(id) ON DELETE CASCADE,
  lote_id      uuid NOT NULL REFERENCES item_lotes(id),
  quantidade   numeric(14,3) NOT NULL CHECK (quantidade > 0),
  doc_id       uuid,
  ref_id       uuid,
  PRIMARY KEY (movimento_id, lote_id)
);
CREATE INDEX estoque_movimento_lotes_doc_idx ON estoque_movimento_lotes (tenant_id, doc_id) WHERE doc_id IS NOT NULL;
CREATE INDEX estoque_movimento_lotes_lote_idx ON estoque_movimento_lotes (tenant_id, lote_id);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['item_lotes','item_lote_lojas','estoque_movimento_lotes'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

GRANT SELECT, INSERT, UPDATE, DELETE ON item_lotes, item_lote_lojas, estoque_movimento_lotes TO nitrous_app;

-- Lote e validade que o usuário digita na entrada (compra e recebimento); o lote nasce quando a entrada é lançada.
ALTER TABLE compra_itens
  ADD COLUMN lote            text CHECK (lote IS NULL OR length(lote) BETWEEN 1 AND 40),
  ADD COLUMN lote_validade   date,
  ADD COLUMN lote_fabricacao date;
ALTER TABLE compra_recebimento_itens
  ADD COLUMN lote            text CHECK (lote IS NULL OR length(lote) BETWEEN 1 AND 40),
  ADD COLUMN lote_validade   date,
  ADD COLUMN lote_fabricacao date;

-- Lotes que o usuário escolheu na linha da venda ([{lote_id, quantidade}]); vazio = o sistema escolhe (FEFO ou FIFO).
ALTER TABLE pedido_itens ADD COLUMN lotes jsonb;

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE pedido_itens DROP COLUMN lotes;
ALTER TABLE compra_recebimento_itens DROP COLUMN lote_fabricacao, DROP COLUMN lote_validade, DROP COLUMN lote;
ALTER TABLE compra_itens DROP COLUMN lote_fabricacao, DROP COLUMN lote_validade, DROP COLUMN lote;
DROP TABLE estoque_movimento_lotes, item_lote_lojas, item_lotes CASCADE;
DROP FUNCTION app_lote_negativo();
ALTER TABLE itens DROP COLUMN lote_validade_obrigatoria, DROP COLUMN lote_vencido, DROP COLUMN lote_saida, DROP COLUMN lote_alerta_dias, DROP COLUMN controla_lote;
