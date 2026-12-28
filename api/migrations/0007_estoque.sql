-- +goose Up
-- Módulo Estoque: movimentações (fonte única do saldo), ajustes, transferências entre lojas,
-- compras (produtos e serviços) com situações, cotações com resposta do fornecedor por link,
-- centros de custo, modelos de e-mail e configurações.

CREATE TABLE estoque_movimentos (
  id            uuid PRIMARY KEY,
  tenant_id     uuid NOT NULL REFERENCES tenants(id),
  loja_id       uuid NOT NULL REFERENCES lojas(id),
  item_id       uuid NOT NULL REFERENCES itens(id),
  tipo          text NOT NULL CHECK (tipo IN ('entrada','saida')),
  quantidade    numeric(14,3) NOT NULL CHECK (quantidade > 0),
  saldo_apos    numeric(14,3) NOT NULL,
  custo_unit    numeric(14,4) NOT NULL DEFAULT 0,
  origem        text NOT NULL CHECK (origem IN ('saldo_inicial','cadastro','ajuste','zerar','transferencia','compra','estorno_compra')),
  origem_id     uuid,
  origem_numero bigint,
  entidade      text,
  descricao     text,
  ator_id       uuid,
  ator_nome     text,
  created_at    timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX estoque_movimentos_item_idx ON estoque_movimentos (tenant_id, item_id, created_at DESC);
CREATE INDEX estoque_movimentos_origem_idx ON estoque_movimentos (tenant_id, origem, origem_id);

CREATE TABLE estoque_ajustes (
  id           uuid PRIMARY KEY,
  tenant_id    uuid NOT NULL REFERENCES tenants(id),
  loja_id      uuid NOT NULL REFERENCES lojas(id),
  numero       bigint NOT NULL,
  tipo         text NOT NULL CHECK (tipo IN ('entrada','saida','zerar')),
  frete        numeric(14,2) NOT NULL DEFAULT 0,
  total        numeric(14,2) NOT NULL DEFAULT 0,
  observacoes  text,
  created_by   uuid,
  ator_nome    text,
  created_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, loja_id, numero)
);
CREATE INDEX ON estoque_ajustes (tenant_id, loja_id, created_at DESC);

CREATE TABLE estoque_ajuste_itens (
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  ajuste_id   uuid NOT NULL REFERENCES estoque_ajustes(id) ON DELETE CASCADE,
  ordem       int NOT NULL,
  item_id     uuid NOT NULL REFERENCES itens(id),
  tipo        text NOT NULL CHECK (tipo IN ('entrada','saida')),
  quantidade  numeric(14,3) NOT NULL CHECK (quantidade > 0),
  custo_unit  numeric(14,4) NOT NULL DEFAULT 0,
  PRIMARY KEY (ajuste_id, ordem)
);

CREATE TABLE transferencias (
  id               uuid PRIMARY KEY,
  tenant_id        uuid NOT NULL REFERENCES tenants(id),
  numero           bigint NOT NULL,
  loja_origem_id   uuid NOT NULL REFERENCES lojas(id),
  loja_destino_id  uuid NOT NULL REFERENCES lojas(id),
  total            numeric(14,2) NOT NULL DEFAULT 0,
  observacoes      text,
  nfe_numero       text,
  created_by       uuid,
  ator_nome        text,
  created_at       timestamptz NOT NULL DEFAULT now(),
  CHECK (loja_origem_id <> loja_destino_id),
  UNIQUE (tenant_id, loja_origem_id, numero)
);

CREATE TABLE transferencia_itens (
  tenant_id         uuid NOT NULL REFERENCES tenants(id),
  transferencia_id  uuid NOT NULL REFERENCES transferencias(id) ON DELETE CASCADE,
  ordem             int NOT NULL,
  item_id           uuid NOT NULL REFERENCES itens(id),
  quantidade        numeric(14,3) NOT NULL CHECK (quantidade > 0),
  custo_unit        numeric(14,4) NOT NULL DEFAULT 0,
  PRIMARY KEY (transferencia_id, ordem)
);

CREATE TABLE centros_custo (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  nome        text NOT NULL,
  ativo       boolean NOT NULL DEFAULT true,
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);

CREATE TABLE situacoes_compra (
  id                 uuid PRIMARY KEY,
  tenant_id          uuid NOT NULL REFERENCES tenants(id),
  nome               text NOT NULL,
  cor                text NOT NULL DEFAULT 'cinza',
  padrao             boolean NOT NULL DEFAULT false,
  exibir_listagem    boolean NOT NULL DEFAULT true,
  lancamento         text NOT NULL CHECK (lancamento IN ('nao','estoque_financeiro','estoque','financeiro')),
  permite_edicao     boolean NOT NULL DEFAULT true,
  grupos_bloqueados  uuid[] NOT NULL DEFAULT '{}',
  ordem              int NOT NULL DEFAULT 0,
  created_by         uuid,
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);

CREATE TABLE cotacoes (
  id                    uuid PRIMARY KEY,
  tenant_id             uuid NOT NULL REFERENCES tenants(id),
  loja_id               uuid NOT NULL REFERENCES lojas(id),
  numero                bigint NOT NULL,
  data                  date NOT NULL,
  prazo                 date,
  obs_fornecedor        text,
  obs_internas          text,
  campos_extras         jsonb NOT NULL DEFAULT '{}',
  enviada_em            timestamptz,
  deleted_at            timestamptz,
  created_by            uuid,
  created_at            timestamptz NOT NULL DEFAULT now(),
  updated_at            timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, loja_id, numero)
);

CREATE TABLE cotacao_itens (
  id           uuid PRIMARY KEY,
  tenant_id    uuid NOT NULL REFERENCES tenants(id),
  cotacao_id   uuid NOT NULL REFERENCES cotacoes(id) ON DELETE CASCADE,
  ordem        int NOT NULL,
  item_id      uuid NOT NULL REFERENCES itens(id),
  detalhes     text,
  quantidade   numeric(14,3) NOT NULL CHECK (quantidade > 0),
  unidade      text NOT NULL DEFAULT ''
);

CREATE TABLE cotacao_fornecedores (
  id              uuid PRIMARY KEY,
  tenant_id       uuid NOT NULL REFERENCES tenants(id),
  cotacao_id      uuid NOT NULL REFERENCES cotacoes(id) ON DELETE CASCADE,
  fornecedor_id   uuid NOT NULL REFERENCES pessoas(id),
  email           text NOT NULL,
  celular         text,
  token           text NOT NULL UNIQUE,
  enviado_em      timestamptz,
  respondido_em   timestamptz,
  frete           numeric(14,2),
  prazo_entrega   date,
  observacoes     text,
  compra_id       uuid,
  UNIQUE (cotacao_id, fornecedor_id)
);

CREATE TABLE cotacao_respostas (
  tenant_id                uuid NOT NULL REFERENCES tenants(id),
  cotacao_fornecedor_id    uuid NOT NULL REFERENCES cotacao_fornecedores(id) ON DELETE CASCADE,
  cotacao_item_id          uuid NOT NULL REFERENCES cotacao_itens(id) ON DELETE CASCADE,
  valor_unit               numeric(14,4) NOT NULL CHECK (valor_unit >= 0),
  PRIMARY KEY (cotacao_fornecedor_id, cotacao_item_id)
);

CREATE TABLE compras (
  id                    uuid PRIMARY KEY,
  tenant_id             uuid NOT NULL REFERENCES tenants(id),
  loja_id               uuid NOT NULL REFERENCES lojas(id),
  tipo                  text NOT NULL CHECK (tipo IN ('produto','servico')),
  numero                bigint NOT NULL,
  fornecedor_id         uuid NOT NULL REFERENCES pessoas(id),
  data_emissao          date NOT NULL,
  situacao_id           uuid NOT NULL REFERENCES situacoes_compra(id),
  nfe_numero            text,
  nfe_chave             text,
  centro_custo_id       uuid REFERENCES centros_custo(id),
  transportadora_id     uuid REFERENCES pessoas(id),
  frete                 numeric(14,2) NOT NULL DEFAULT 0,
  frete_soma            boolean NOT NULL DEFAULT true,
  impostos              numeric(14,2) NOT NULL DEFAULT 0,
  impostos_soma         boolean NOT NULL DEFAULT false,
  desconto              numeric(14,4) NOT NULL DEFAULT 0,
  desconto_tipo         text NOT NULL DEFAULT 'valor' CHECK (desconto_tipo IN ('valor','percentual')),
  total_itens           numeric(14,2) NOT NULL DEFAULT 0,
  total                 numeric(14,2) NOT NULL DEFAULT 0,
  forma_pagamento       text NOT NULL DEFAULT 'avista' CHECK (forma_pagamento IN ('avista','parcelado')),
  observacoes           text,
  observacoes_internas  text,
  campos_extras         jsonb NOT NULL DEFAULT '{}',
  cotacao_id            uuid REFERENCES cotacoes(id),
  estoque_lancado       boolean NOT NULL DEFAULT false,
  busca                 text NOT NULL DEFAULT '',
  deleted_at            timestamptz,
  created_by            uuid,
  created_at            timestamptz NOT NULL DEFAULT now(),
  updated_at            timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, loja_id, numero)
);
CREATE INDEX compras_lista_idx ON compras (tenant_id, loja_id, tipo, data_emissao DESC) WHERE deleted_at IS NULL;
CREATE INDEX compras_busca_trgm ON compras USING gin (busca gin_trgm_ops);

CREATE TABLE compra_itens (
  tenant_id    uuid NOT NULL REFERENCES tenants(id),
  compra_id    uuid NOT NULL REFERENCES compras(id) ON DELETE CASCADE,
  ordem        int NOT NULL,
  item_id      uuid NOT NULL REFERENCES itens(id),
  tipo         text NOT NULL CHECK (tipo IN ('produto','servico')),
  detalhes     text,
  quantidade   numeric(14,3) NOT NULL CHECK (quantidade > 0),
  unidade      text NOT NULL DEFAULT '',
  custo_unit   numeric(14,4) NOT NULL CHECK (custo_unit >= 0),
  desconto     numeric(14,2) NOT NULL DEFAULT 0,
  subtotal     numeric(14,2) NOT NULL,
  PRIMARY KEY (compra_id, ordem)
);

CREATE TABLE compra_parcelas (
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  compra_id   uuid NOT NULL REFERENCES compras(id) ON DELETE CASCADE,
  numero      int NOT NULL,
  vencimento  date NOT NULL,
  valor       numeric(14,2) NOT NULL,
  forma       text NOT NULL DEFAULT 'boleto',
  PRIMARY KEY (compra_id, numero)
);

ALTER TABLE cotacao_fornecedores ADD CONSTRAINT cotacao_fornecedores_compra_fk FOREIGN KEY (compra_id) REFERENCES compras(id) ON DELETE SET NULL;

CREATE TABLE modelos_email (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  modelo      text NOT NULL CHECK (modelo IN ('cotacao','compra')),
  assunto     text NOT NULL,
  corpo       text NOT NULL,
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, modelo)
);

CREATE TABLE estoque_config (
  tenant_id   uuid PRIMARY KEY REFERENCES tenants(id),
  config      jsonb NOT NULL DEFAULT '{}',
  updated_at  timestamptz NOT NULL DEFAULT now()
);

-- campos extras e anexos valem também para compras e cotações
ALTER TABLE campos_extras DROP CONSTRAINT campos_extras_entidade_check;
ALTER TABLE campos_extras ADD CONSTRAINT campos_extras_entidade_check CHECK (entidade IN ('cliente','fornecedor','transportadora','funcionario','produto','servico','compra','cotacao'));
ALTER TABLE campos_extras DROP CONSTRAINT campos_extras_tipo_check;
ALTER TABLE campos_extras ADD CONSTRAINT campos_extras_tipo_check CHECK (tipo IN ('texto','numero','data','lista','multipla','cpf','cnpj'));
ALTER TABLE campos_extras ADD COLUMN impressao text NOT NULL DEFAULT 'preenchido' CHECK (impressao IN ('preenchido','sempre','nunca'));

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['estoque_movimentos','estoque_ajustes','estoque_ajuste_itens','transferencias','transferencia_itens','centros_custo',
    'situacoes_compra','cotacoes','cotacao_itens','cotacao_fornecedores','cotacao_respostas','compras','compra_itens','compra_parcelas','modelos_email','estoque_config'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- Cadastros básicos do Estoque para uma empresa (usado aqui e no cadastro de empresa nova).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_seed_estoque(t uuid) RETURNS void LANGUAGE sql AS $$
  INSERT INTO situacoes_compra (id, tenant_id, nome, cor, padrao, exibir_listagem, lancamento, ordem) VALUES
    (gen_random_uuid(), t, 'Em aberto', 'cinza', false, true, 'nao', 1),
    (gen_random_uuid(), t, 'Em andamento', 'amarelo', false, true, 'nao', 2),
    (gen_random_uuid(), t, 'Confirmada', 'verde', true, true, 'estoque_financeiro', 3),
    (gen_random_uuid(), t, 'Cancelada', 'vermelho', false, false, 'nao', 4)
  ON CONFLICT DO NOTHING;
  INSERT INTO modelos_email (id, tenant_id, modelo, assunto, corpo) VALUES
    (gen_random_uuid(), t, 'cotacao', 'Cotação de preços nº [codigo]',
     E'Olá, [fornecedor]!\n\nGostaríamos de receber os seus preços para a cotação nº [codigo].\nResponda pelo link abaixo:\n\n[link]\n\nPrazo de recebimento: [prazo]\n\nObrigado,\n[empresa]'),
    (gen_random_uuid(), t, 'compra', 'Nossa compra do dia [data] no valor de R$ [valor_total]',
     E'Olá, [fornecedor]!\n\nSegue a nossa compra nº [codigo] do dia [data], no valor de R$ [valor_total].\n\nObrigado,\n[empresa]')
  ON CONFLICT DO NOTHING;
  INSERT INTO estoque_config (tenant_id) VALUES (t) ON CONFLICT DO NOTHING;
$$;
-- +goose StatementEnd

SELECT app_seed_estoque(id) FROM tenants;

-- O saldo atual de cada produto vira um movimento "Saldo inicial", para o histórico fechar com o saldo.
INSERT INTO estoque_movimentos (id, tenant_id, loja_id, item_id, tipo, quantidade, saldo_apos, custo_unit, origem, descricao)
SELECT gen_random_uuid(), il.tenant_id, il.loja_id, il.item_id, CASE WHEN il.atual > 0 THEN 'entrada' ELSE 'saida' END,
       abs(il.atual), il.atual, i.custo + i.despesas_acessorias + i.outras_despesas, 'saldo_inicial', 'Saldo inicial'
FROM item_lojas il JOIN itens i ON i.id = il.item_id
WHERE il.atual <> 0;

-- O grupo Vendedor passa a ver o estoque.
UPDATE grupos_acesso
SET permissoes = permissoes || ARRAY['estoque.movimentacoes.ver']
WHERE nome = 'Vendedor' AND NOT sistema AND NOT ('estoque.movimentacoes.ver' = ANY(permissoes));

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE estoque_config, modelos_email, compra_parcelas, compra_itens, cotacao_respostas, cotacao_fornecedores CASCADE;
DROP TABLE compras, cotacao_itens, cotacoes, situacoes_compra, centros_custo, transferencia_itens, transferencias, estoque_ajuste_itens, estoque_ajustes, estoque_movimentos CASCADE;
DROP FUNCTION app_seed_estoque(uuid);
ALTER TABLE campos_extras DROP COLUMN impressao;
