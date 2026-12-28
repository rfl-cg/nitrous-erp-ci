-- +goose Up
-- Módulo Vendas (etapa 3.1): orçamento e venda são o MESMO documento (pedidos), em etapas diferentes.
-- "Gerar venda" converte o próprio pedido: ele ganha o número de venda e mantém o de orçamento,
-- o link do cliente e todo o histórico.

CREATE TABLE canais_venda (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  nome        text NOT NULL,
  padrao      boolean NOT NULL DEFAULT false,
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);

CREATE TABLE formas_pagamento (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  nome        text NOT NULL,
  tipo        text NOT NULL DEFAULT 'outro' CHECK (tipo IN ('dinheiro','pix','cartao_credito','cartao_debito','boleto','transferencia','cheque','vale','outro')),
  ativo       boolean NOT NULL DEFAULT true,
  ordem       int NOT NULL DEFAULT 0,
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);

-- Mensagens de orçamentos e vendas (e-mail + SMS; o WhatsApp tem texto fixo). Várias por modelo, uma padrão.
CREATE TABLE modelos_mensagem (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  modelo      text NOT NULL CHECK (modelo IN ('orcamento','venda')),
  assunto     text NOT NULL,
  corpo_email text NOT NULL,
  corpo_sms   text NOT NULL DEFAULT '',
  padrao      boolean NOT NULL DEFAULT false,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON modelos_mensagem (tenant_id, modelo);

CREATE TABLE situacoes_pedido (
  id                 uuid PRIMARY KEY,
  tenant_id          uuid NOT NULL REFERENCES tenants(id),
  etapa              text NOT NULL CHECK (etapa IN ('orcamento','venda')),
  nome               text NOT NULL,
  cor                text NOT NULL DEFAULT 'cinza',
  padrao             boolean NOT NULL DEFAULT false,
  permite_edicao     boolean NOT NULL DEFAULT true,
  exibir_listagem    boolean NOT NULL DEFAULT true,
  exibir_link        boolean NOT NULL DEFAULT true,
  lanca_estoque      boolean NOT NULL DEFAULT false,
  lanca_financeiro   boolean NOT NULL DEFAULT false,
  nota_produto       text NOT NULL DEFAULT 'nao' CHECK (nota_produto IN ('nao','gerar','emitir')),
  nota_servico       text NOT NULL DEFAULT 'nao' CHECK (nota_servico IN ('nao','gerar','emitir')),
  enviar_mensagem    boolean NOT NULL DEFAULT false,
  mensagem_id        uuid REFERENCES modelos_mensagem(id) ON DELETE SET NULL,
  assinatura         boolean NOT NULL DEFAULT false,
  sugere_venda_id    uuid REFERENCES situacoes_pedido(id) ON DELETE SET NULL,
  grupos_bloqueados  uuid[] NOT NULL DEFAULT '{}',
  ordem              int NOT NULL DEFAULT 0,
  created_by         uuid,
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, etapa, nome)
);

CREATE TABLE pedidos (
  id                     uuid PRIMARY KEY,
  tenant_id              uuid NOT NULL REFERENCES tenants(id),
  loja_id                uuid NOT NULL REFERENCES lojas(id),
  etapa                  text NOT NULL CHECK (etapa IN ('orcamento','venda')),
  tipo                   text NOT NULL DEFAULT 'produto' CHECK (tipo IN ('produto','servico')),
  origem                 text NOT NULL DEFAULT 'normal' CHECK (origem IN ('normal','balcao')),
  numero_orcamento       bigint,
  numero_venda           bigint,
  situacao_orcamento_id  uuid REFERENCES situacoes_pedido(id),
  situacao_venda_id      uuid REFERENCES situacoes_pedido(id),
  cliente_id             uuid REFERENCES pessoas(id),
  vendedor_id            uuid REFERENCES funcionarios(id),
  canal_id               uuid REFERENCES canais_venda(id),
  centro_custo_id        uuid REFERENCES centros_custo(id),
  data_orcamento         date,
  data_venda             date,
  validade               text,
  prazo_entrega          date,
  aos_cuidados           text,
  introducao             text,
  transportadora_id      uuid REFERENCES pessoas(id),
  frete                  numeric(14,2) NOT NULL DEFAULT 0,
  endereco_entrega       jsonb,
  desconto               numeric(14,4) NOT NULL DEFAULT 0,
  desconto_tipo          text NOT NULL DEFAULT 'valor' CHECK (desconto_tipo IN ('valor','percentual')),
  total_produtos         numeric(14,2) NOT NULL DEFAULT 0,
  total_servicos         numeric(14,2) NOT NULL DEFAULT 0,
  total                  numeric(14,2) NOT NULL DEFAULT 0,
  exibir_total           boolean NOT NULL DEFAULT true,
  condicao               text NOT NULL DEFAULT 'avista' CHECK (condicao IN ('sem','avista','parcelado')),
  observacoes            text,
  observacoes_internas   text,
  campos_extras          jsonb NOT NULL DEFAULT '{}',
  token                  text NOT NULL UNIQUE,
  estoque_lancado        boolean NOT NULL DEFAULT false,
  copia_de               uuid,
  convertido_em          timestamptz,
  busca                  text NOT NULL DEFAULT '',
  created_by             uuid,
  created_at             timestamptz NOT NULL DEFAULT now(),
  updated_at             timestamptz NOT NULL DEFAULT now(),
  deleted_at             timestamptz,
  UNIQUE (tenant_id, loja_id, numero_orcamento),
  UNIQUE (tenant_id, loja_id, numero_venda),
  CHECK (numero_orcamento IS NOT NULL OR numero_venda IS NOT NULL),
  CHECK (etapa = 'orcamento' OR numero_venda IS NOT NULL)
);
CREATE INDEX ON pedidos (tenant_id, loja_id, etapa, data_venda DESC) WHERE deleted_at IS NULL;
CREATE INDEX ON pedidos (tenant_id, loja_id, data_orcamento DESC) WHERE deleted_at IS NULL AND numero_orcamento IS NOT NULL;
CREATE INDEX ON pedidos (tenant_id, cliente_id);

CREATE TABLE pedido_itens (
  tenant_id      uuid NOT NULL REFERENCES tenants(id),
  pedido_id      uuid NOT NULL REFERENCES pedidos(id) ON DELETE CASCADE,
  ordem          int NOT NULL,
  item_id        uuid NOT NULL REFERENCES itens(id),
  tipo           text NOT NULL CHECK (tipo IN ('produto','servico')),
  detalhes       text,
  quantidade     numeric(14,3) NOT NULL CHECK (quantidade > 0),
  unidade        text NOT NULL DEFAULT '',
  tabela_id      uuid REFERENCES tabelas_preco(id),
  valor_unit     numeric(14,4) NOT NULL DEFAULT 0,
  desconto       numeric(14,4) NOT NULL DEFAULT 0,
  desconto_tipo  text NOT NULL DEFAULT 'valor' CHECK (desconto_tipo IN ('valor','percentual')),
  subtotal       numeric(14,2) NOT NULL DEFAULT 0,
  custo_unit     numeric(14,4) NOT NULL DEFAULT 0,
  PRIMARY KEY (pedido_id, ordem)
);
CREATE INDEX ON pedido_itens (tenant_id, item_id);

CREATE TABLE pedido_parcelas (
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  pedido_id   uuid NOT NULL REFERENCES pedidos(id) ON DELETE CASCADE,
  numero      int NOT NULL,
  vencimento  date NOT NULL,
  valor       numeric(14,2) NOT NULL,
  forma_id    uuid REFERENCES formas_pagamento(id),
  observacao  text,
  PRIMARY KEY (pedido_id, numero)
);

-- Aba "Envios": o que foi mandado ao cliente.
CREATE TABLE pedido_envios (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  pedido_id   uuid NOT NULL REFERENCES pedidos(id) ON DELETE CASCADE,
  canal       text NOT NULL CHECK (canal IN ('email','whatsapp','sms')),
  destino     text NOT NULL,
  assunto     text,
  status      text NOT NULL CHECK (status IN ('enviado','falhou')),
  erro        text,
  automatico  boolean NOT NULL DEFAULT false,
  ator_nome   text,
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON pedido_envios (tenant_id, pedido_id, created_at DESC);

-- Aba "Anotações": comentários da equipe em qualquer registro (pedido agora; compras, OS… depois).
CREATE TABLE anotacoes (
  id           uuid PRIMARY KEY,
  tenant_id    uuid NOT NULL REFERENCES tenants(id),
  entidade     text NOT NULL,
  entidade_id  uuid NOT NULL,
  texto        text NOT NULL,
  mencoes      uuid[] NOT NULL DEFAULT '{}',
  ator_id      uuid,
  ator_nome    text,
  created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON anotacoes (tenant_id, entidade, entidade_id, created_at);

CREATE TABLE vendas_config (
  tenant_id   uuid PRIMARY KEY REFERENCES tenants(id),
  config      jsonb NOT NULL DEFAULT '{}',
  updated_at  timestamptz NOT NULL DEFAULT now()
);

-- a venda movimenta o estoque pela mesma porta do resto
ALTER TABLE estoque_movimentos DROP CONSTRAINT estoque_movimentos_origem_check;
ALTER TABLE estoque_movimentos ADD CONSTRAINT estoque_movimentos_origem_check
  CHECK (origem IN ('saldo_inicial','cadastro','ajuste','zerar','transferencia','compra','estorno_compra','venda','estorno_venda'));

-- campos extras de orçamentos e de vendas
ALTER TABLE campos_extras DROP CONSTRAINT campos_extras_entidade_check;
ALTER TABLE campos_extras ADD CONSTRAINT campos_extras_entidade_check
  CHECK (entidade IN ('cliente','fornecedor','transportadora','funcionario','produto','servico','compra','cotacao','orcamento','venda'));

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['canais_venda','formas_pagamento','modelos_mensagem','situacoes_pedido','pedidos','pedido_itens','pedido_parcelas',
    'pedido_envios','anotacoes','vendas_config'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- Cadastros básicos de Vendas para uma empresa (usado aqui e no cadastro de empresa nova).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_seed_vendas(t uuid) RETURNS void LANGUAGE plpgsql AS $$
DECLARE concretizada uuid;
BEGIN
  IF EXISTS (SELECT 1 FROM situacoes_pedido WHERE tenant_id = t) THEN
    RETURN;
  END IF;
  INSERT INTO canais_venda (id, tenant_id, nome, padrao) VALUES
    (gen_random_uuid(), t, 'Presencial', true),
    (gen_random_uuid(), t, 'Telemarketing', false),
    (gen_random_uuid(), t, 'Internet', false)
  ON CONFLICT DO NOTHING;
  INSERT INTO formas_pagamento (id, tenant_id, nome, tipo, ordem) VALUES
    (gen_random_uuid(), t, 'Dinheiro', 'dinheiro', 1),
    (gen_random_uuid(), t, 'Pix', 'pix', 2),
    (gen_random_uuid(), t, 'Cartão de crédito', 'cartao_credito', 3),
    (gen_random_uuid(), t, 'Cartão de débito', 'cartao_debito', 4),
    (gen_random_uuid(), t, 'Boleto bancário', 'boleto', 5),
    (gen_random_uuid(), t, 'Transferência', 'transferencia', 6),
    (gen_random_uuid(), t, 'Cheque', 'cheque', 7)
  ON CONFLICT DO NOTHING;
  INSERT INTO modelos_mensagem (id, tenant_id, modelo, assunto, corpo_email, corpo_sms, padrao) VALUES
    (gen_random_uuid(), t, 'orcamento', 'Proposta comercial',
     E'Olá [nome_cliente]\nSegue nossa proposta comercial, qualquer dúvida estamos a sua disposição.\n\n[link]',
     'Olá [nome_cliente] Segue nossa proposta comercial, qualquer dúvida estamos a sua disposição.', true),
    (gen_random_uuid(), t, 'venda', 'Seu pedido do dia [data] no valor de R$ [valor_total]',
     E'Olá [nome_cliente]\nEstou lhe enviando a venda realizada no dia [data], qualquer dúvida estamos a sua disposição.\n\n[link]',
     'Olá [nome_cliente]! Sua venda [codigo] do dia [data], no valor de R$ [valor_total], está disponível.', true);
  concretizada := gen_random_uuid();
  INSERT INTO situacoes_pedido (id, tenant_id, etapa, nome, cor, padrao, exibir_listagem, lanca_estoque, lanca_financeiro, ordem) VALUES
    (gen_random_uuid(), t, 'venda', 'Em aberto', 'cinza', false, true, false, false, 1),
    (gen_random_uuid(), t, 'venda', 'Em andamento', 'amarelo', false, true, false, false, 2),
    (concretizada, t, 'venda', 'Concretizada', 'verde', true, true, true, true, 3),
    (gen_random_uuid(), t, 'venda', 'Cancelada', 'vermelho', false, false, false, false, 4);
  INSERT INTO situacoes_pedido (id, tenant_id, etapa, nome, cor, padrao, exibir_listagem, sugere_venda_id, ordem) VALUES
    (gen_random_uuid(), t, 'orcamento', 'Em aberto', 'cinza', true, true, NULL, 1),
    (gen_random_uuid(), t, 'orcamento', 'Em andamento', 'amarelo', false, true, NULL, 2),
    (gen_random_uuid(), t, 'orcamento', 'Concretizado', 'verde', false, true, concretizada, 3),
    (gen_random_uuid(), t, 'orcamento', 'Cancelado', 'vermelho', false, false, NULL, 4);
  INSERT INTO vendas_config (tenant_id) VALUES (t) ON CONFLICT DO NOTHING;
END $$;
-- +goose StatementEnd

SELECT app_seed_vendas(id) FROM tenants;

-- O grupo Vendedor passa a fazer orçamentos e vendas.
UPDATE grupos_acesso
SET permissoes = permissoes || ARRAY['vendas.orcamentos.ver','vendas.orcamentos.criar','vendas.orcamentos.editar','vendas.vendas.ver','vendas.vendas.criar','vendas.vendas.editar']
WHERE nome = 'Vendedor' AND NOT sistema AND NOT ('vendas.vendas.ver' = ANY(permissoes));

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE vendas_config, anotacoes, pedido_envios, pedido_parcelas, pedido_itens, pedidos, situacoes_pedido, modelos_mensagem, formas_pagamento, canais_venda CASCADE;
DROP FUNCTION app_seed_vendas(uuid);
