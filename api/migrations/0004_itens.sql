-- +goose Up
-- Módulo Itens: produtos e serviços, tabelas de preço, grupos, unidades, grades, estoque por loja e etiquetas.

CREATE TABLE unidades (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  nome        text NOT NULL,
  sigla       text NOT NULL,
  padrao      boolean NOT NULL DEFAULT false,
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, sigla)
);

CREATE TABLE grupos_produtos (
  id              uuid PRIMARY KEY,
  tenant_id       uuid NOT NULL REFERENCES tenants(id),
  nome            text NOT NULL,
  pai_id          uuid REFERENCES grupos_produtos(id) ON DELETE SET NULL,
  slug            text NOT NULL DEFAULT '',
  regras_fiscais  jsonb NOT NULL DEFAULT '[]',
  created_by      uuid,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);

CREATE TABLE tabelas_preco (
  id                 uuid PRIMARY KEY,
  tenant_id          uuid NOT NULL REFERENCES tenants(id),
  nome               text NOT NULL,
  lucro_pct          numeric(7,2) NOT NULL DEFAULT 0,
  forma_utilizacao   text NOT NULL DEFAULT 'ilimitada' CHECK (forma_utilizacao IN ('ilimitada','regras')),
  padrao             boolean NOT NULL DEFAULT false,
  ativo              boolean NOT NULL DEFAULT true,
  created_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);

CREATE TABLE tabela_preco_lojas (
  tenant_id  uuid NOT NULL REFERENCES tenants(id),
  tabela_id  uuid NOT NULL REFERENCES tabelas_preco(id) ON DELETE CASCADE,
  loja_id    uuid NOT NULL REFERENCES lojas(id) ON DELETE CASCADE,
  PRIMARY KEY (tabela_id, loja_id)
);

CREATE TABLE grades (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  nome        text NOT NULL,
  valores     text[] NOT NULL DEFAULT '{}',
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);

CREATE TABLE itens (
  id                   uuid PRIMARY KEY,
  tenant_id            uuid NOT NULL REFERENCES tenants(id),
  tipo                 text NOT NULL CHECK (tipo IN ('produto','servico')),
  codigo               text NOT NULL,
  codigo_barras        text,
  nome                 text NOT NULL,
  grupo_id             uuid REFERENCES grupos_produtos(id) ON DELETE SET NULL,
  unidade_id           uuid REFERENCES unidades(id),
  unidade_compra_id    uuid REFERENCES unidades(id),
  fator_compra         numeric(14,4) NOT NULL DEFAULT 1,
  ativo                boolean NOT NULL DEFAULT true,
  movimenta_estoque    boolean NOT NULL DEFAULT true,
  emite_nota           boolean NOT NULL DEFAULT true,
  vendido_separado     boolean NOT NULL DEFAULT true,
  vende_pdv            boolean NOT NULL DEFAULT true,
  possui_variacoes     boolean NOT NULL DEFAULT false,
  possui_composicao    boolean NOT NULL DEFAULT false,
  pai_id               uuid REFERENCES itens(id) ON DELETE CASCADE,
  variacao             text,
  comissao_pct         numeric(5,2),
  custo                numeric(14,4) NOT NULL DEFAULT 0,
  despesas_acessorias  numeric(14,4) NOT NULL DEFAULT 0,
  outras_despesas      numeric(14,4) NOT NULL DEFAULT 0,
  custo_medio          numeric(14,4),
  valor_venda          numeric(14,2),
  peso_bruto           numeric(12,3),
  peso_liquido         numeric(12,3),
  largura              numeric(12,3),
  altura               numeric(12,3),
  comprimento          numeric(12,3),
  descricao            text,
  ncm                  text,
  cest                 text,
  origem               smallint CHECK (origem BETWEEN 0 AND 8),
  cod_beneficio        text,
  fci                  text,
  produto_especifico   text NOT NULL DEFAULT 'nao',
  regras_fiscais       jsonb NOT NULL DEFAULT '[]',
  fiscal_servico       jsonb NOT NULL DEFAULT '{}',
  campos_extras        jsonb NOT NULL DEFAULT '{}',
  busca                text NOT NULL DEFAULT '',
  foto_key             text,
  deleted_at           timestamptz,
  created_by           uuid,
  created_at           timestamptz NOT NULL DEFAULT now(),
  updated_at           timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX itens_codigo_uq ON itens (tenant_id, codigo) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX itens_barras_uq ON itens (tenant_id, codigo_barras) WHERE codigo_barras IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX itens_lista_idx ON itens (tenant_id, tipo, nome) WHERE deleted_at IS NULL;
CREATE INDEX itens_pai_idx ON itens (pai_id) WHERE pai_id IS NOT NULL;
CREATE INDEX itens_busca_trgm ON itens USING gin (busca gin_trgm_ops);

CREATE TABLE item_precos (
  tenant_id  uuid NOT NULL REFERENCES tenants(id),
  item_id    uuid NOT NULL REFERENCES itens(id) ON DELETE CASCADE,
  tabela_id  uuid NOT NULL REFERENCES tabelas_preco(id) ON DELETE CASCADE,
  lucro_pct  numeric(9,4) NOT NULL DEFAULT 0,
  valor      numeric(14,2) NOT NULL DEFAULT 0,
  PRIMARY KEY (item_id, tabela_id)
);

CREATE TABLE item_lojas (
  tenant_id  uuid NOT NULL REFERENCES tenants(id),
  item_id    uuid NOT NULL REFERENCES itens(id) ON DELETE CASCADE,
  loja_id    uuid NOT NULL REFERENCES lojas(id) ON DELETE CASCADE,
  minimo     numeric(14,3) NOT NULL DEFAULT 0,
  maximo     numeric(14,3) NOT NULL DEFAULT 0,
  atual      numeric(14,3) NOT NULL DEFAULT 0,
  PRIMARY KEY (item_id, loja_id)
);

CREATE TABLE item_fornecedores (
  tenant_id      uuid NOT NULL REFERENCES tenants(id),
  item_id        uuid NOT NULL REFERENCES itens(id) ON DELETE CASCADE,
  fornecedor_id  uuid NOT NULL REFERENCES pessoas(id) ON DELETE CASCADE,
  codigo_no_fornecedor text,
  PRIMARY KEY (item_id, fornecedor_id)
);

CREATE TABLE item_componentes (
  tenant_id       uuid NOT NULL REFERENCES tenants(id),
  item_id         uuid NOT NULL REFERENCES itens(id) ON DELETE CASCADE,
  componente_id   uuid NOT NULL REFERENCES itens(id),
  quantidade      numeric(14,4) NOT NULL CHECK (quantidade > 0),
  PRIMARY KEY (item_id, componente_id)
);

CREATE TABLE modelos_etiqueta (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  nome        text NOT NULL,
  config      jsonb NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);

-- campos extras e anexos passam a valer também para itens
ALTER TABLE campos_extras DROP CONSTRAINT campos_extras_entidade_check;
ALTER TABLE campos_extras ADD CONSTRAINT campos_extras_entidade_check CHECK (entidade IN ('cliente','fornecedor','transportadora','funcionario','produto','servico'));
ALTER TABLE anexos ADD COLUMN ordem int NOT NULL DEFAULT 0;

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['unidades','grupos_produtos','tabelas_preco','tabela_preco_lojas','grades','itens','item_precos','item_lojas','item_fornecedores','item_componentes','modelos_etiqueta'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- Empresas que já existem ganham os cadastros básicos de Itens.
-- +goose StatementBegin
DO $$
DECLARE t uuid;
BEGIN
  FOR t IN SELECT id FROM tenants LOOP
    INSERT INTO unidades (id, tenant_id, nome, sigla, padrao) VALUES
      (gen_random_uuid(), t, 'Unidade', 'UN', true), (gen_random_uuid(), t, 'Caixa', 'CX', false), (gen_random_uuid(), t, 'Quilograma', 'KG', false),
      (gen_random_uuid(), t, 'Litro', 'LT', false), (gen_random_uuid(), t, 'Pacote', 'PCT', false), (gen_random_uuid(), t, 'Fardo', 'FD', false),
      (gen_random_uuid(), t, 'Dúzia', 'DZ', false), (gen_random_uuid(), t, 'Metro', 'M', false)
    ON CONFLICT DO NOTHING;
    INSERT INTO tabelas_preco (id, tenant_id, nome, lucro_pct, padrao) VALUES (gen_random_uuid(), t, 'Varejo', 30, true) ON CONFLICT DO NOTHING;
    INSERT INTO tabela_preco_lojas (tenant_id, tabela_id, loja_id)
      SELECT t, tp.id, l.id FROM tabelas_preco tp, lojas l WHERE tp.tenant_id = t AND l.tenant_id = t ON CONFLICT DO NOTHING;
  END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE modelos_etiqueta, item_componentes, item_fornecedores, item_lojas, item_precos, itens, grades, tabela_preco_lojas, tabelas_preco, grupos_produtos, unidades;
ALTER TABLE anexos DROP COLUMN ordem;
