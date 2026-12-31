-- OE-10: embalagens e vários códigos de barras por produto. O estoque fica sempre na unidade base do item; a embalagem (caixa,
-- fardo, pacote) só converte quantidade na compra, na venda, na leitura do código e na etiqueta. O código de barras do próprio
-- produto (`itens.codigo_barras`) continua sendo o da unidade; aqui ficam as embalagens e os códigos adicionais.
-- Nenhum código se repete na empresa, entre produtos, variações e embalagens (índice único aqui e gatilhos entre as duas tabelas).
-- A "unidade de compra" e o "fator de compra" do cadastro (OE-02) viram a embalagem de compra (`legado`): o backfill abaixo cria
-- uma para cada produto que tem fator maior que 1, e o service mantém as duas pontas iguais.

-- +goose Up
CREATE TABLE item_embalagens (
  id             uuid PRIMARY KEY,
  tenant_id      uuid NOT NULL REFERENCES tenants(id),
  item_id        uuid NOT NULL REFERENCES itens(id) ON DELETE CASCADE,
  nome           text NOT NULL CHECK (length(btrim(nome)) BETWEEN 1 AND 60),
  sigla          text NOT NULL CHECK (length(btrim(sigla)) BETWEEN 1 AND 12),
  fator          numeric(14,4) NOT NULL CHECK (fator > 0),                       -- quantas unidades base tem a embalagem
  codigo_barras  text CHECK (codigo_barras IS NULL OR length(btrim(codigo_barras)) BETWEEN 1 AND 40),
  preco_venda    numeric(14,2) CHECK (preco_venda IS NULL OR preco_venda >= 0),  -- vazio = unidade × fator
  uso            text NOT NULL DEFAULT 'ambos' CHECK (uso IN ('compra', 'venda', 'ambos')),
  padrao_compra  boolean NOT NULL DEFAULT false,
  padrao_venda   boolean NOT NULL DEFAULT false,
  unidade_id     uuid REFERENCES unidades(id),                                  -- só a embalagem vinda da "unidade de compra" do cadastro
  legado         boolean NOT NULL DEFAULT false,                                -- mantida pelo cadastro do item (unidade de compra + fator)
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  CHECK (NOT padrao_compra OR uso IN ('compra', 'ambos')),
  CHECK (NOT padrao_venda OR uso IN ('venda', 'ambos'))
);
CREATE UNIQUE INDEX item_embalagens_barras_uq ON item_embalagens (tenant_id, codigo_barras) WHERE codigo_barras IS NOT NULL;
CREATE UNIQUE INDEX item_embalagens_sigla_uq ON item_embalagens (item_id, lower(sigla));
CREATE UNIQUE INDEX item_embalagens_padrao_compra_uq ON item_embalagens (item_id) WHERE padrao_compra;
CREATE UNIQUE INDEX item_embalagens_padrao_venda_uq ON item_embalagens (item_id) WHERE padrao_venda;
CREATE INDEX item_embalagens_item_idx ON item_embalagens (tenant_id, item_id);

ALTER TABLE item_embalagens ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON item_embalagens USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON item_embalagens TO nitrous_app;

-- Um código de barras só pode existir uma vez na empresa, mesmo entre as duas tabelas. O bloqueio consultivo serializa duas
-- gravações concorrentes do mesmo código (o índice único só enxerga a própria tabela).
-- +goose StatementBegin
CREATE FUNCTION app_barras_embalagem() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.codigo_barras IS NULL THEN RETURN NEW; END IF;
  PERFORM pg_advisory_xact_lock(hashtextextended(NEW.tenant_id::text || '|' || NEW.codigo_barras, 0));
  IF EXISTS (SELECT 1 FROM itens i WHERE i.tenant_id = NEW.tenant_id AND i.codigo_barras = NEW.codigo_barras AND i.deleted_at IS NULL) THEN
    RAISE EXCEPTION 'código de barras já usado em um produto' USING ERRCODE = '23505', CONSTRAINT = 'item_embalagens_barras_itens';
  END IF;
  RETURN NEW;
END $$;
CREATE FUNCTION app_barras_item() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.codigo_barras IS NULL THEN RETURN NEW; END IF;
  PERFORM pg_advisory_xact_lock(hashtextextended(NEW.tenant_id::text || '|' || NEW.codigo_barras, 0));
  IF EXISTS (SELECT 1 FROM item_embalagens e WHERE e.tenant_id = NEW.tenant_id AND e.codigo_barras = NEW.codigo_barras) THEN
    RAISE EXCEPTION 'código de barras já usado em uma embalagem' USING ERRCODE = '23505', CONSTRAINT = 'itens_barras_embalagens';
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER item_embalagens_barras BEFORE INSERT OR UPDATE OF codigo_barras ON item_embalagens FOR EACH ROW EXECUTE FUNCTION app_barras_embalagem();
CREATE TRIGGER itens_barras_embalagens BEFORE INSERT OR UPDATE OF codigo_barras ON itens FOR EACH ROW WHEN (NEW.codigo_barras IS NOT NULL) EXECUTE FUNCTION app_barras_item();

-- Embalagem mexeu: o aparelho de campo busca o item de novo (a sincronização por `catalogo_atualizado_em`, 0092) e a versão local
-- do catálogo não muda.
CREATE TRIGGER item_embalagens_catalogo_ins AFTER INSERT ON item_embalagens FOR EACH ROW EXECUTE FUNCTION app_catalogo_filho();
CREATE TRIGGER item_embalagens_catalogo_upd AFTER UPDATE ON item_embalagens FOR EACH ROW EXECUTE FUNCTION app_catalogo_filho();
CREATE TRIGGER item_embalagens_catalogo_del AFTER DELETE ON item_embalagens FOR EACH ROW EXECUTE FUNCTION app_catalogo_filho();

-- A unidade de compra do cadastro (fator maior que 1) vira a embalagem de compra padrão.
INSERT INTO item_embalagens (id, tenant_id, item_id, nome, sigla, fator, uso, padrao_compra, unidade_id, legado)
SELECT gen_random_uuid(), i.tenant_id, i.id, coalesce(nullif(btrim(u.nome), ''), 'Embalagem de compra'), coalesce(nullif(btrim(u.sigla), ''), 'EMB'),
       i.fator_compra, 'compra', true, i.unidade_compra_id, true
  FROM itens i LEFT JOIN unidades u ON u.id = i.unidade_compra_id
 WHERE i.fator_compra > 1 AND i.unidade_compra_id IS NOT NULL AND i.deleted_at IS NULL AND i.pai_id IS NULL AND i.tipo = 'produto';

SELECT app_fk_tenant();

-- +goose Down
DROP TRIGGER itens_barras_embalagens ON itens;
DROP TABLE item_embalagens;
DROP FUNCTION app_barras_item();
DROP FUNCTION app_barras_embalagem();
