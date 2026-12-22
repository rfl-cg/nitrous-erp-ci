-- +goose Up
-- Etapa 6: Ordens de serviço. A OS é um documento próprio (ordens_servico), com equipamentos como texto livre,
-- técnicos (funcionários), itens de produto e serviço, parcelas e situações com seis automações.
-- Reaproveita canais de venda, formas de pagamento, centros de custo, anotações e anexos (genéricos).

-- Mensagens de OS (e-mail + SMS; o WhatsApp tem texto fixo).
CREATE TABLE os_mensagens (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  assunto     text NOT NULL,
  corpo_email text NOT NULL,
  corpo_sms   text NOT NULL DEFAULT '',
  padrao      boolean NOT NULL DEFAULT false,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE os_situacoes (
  id                 uuid PRIMARY KEY,
  tenant_id          uuid NOT NULL REFERENCES tenants(id),
  nome               text NOT NULL,
  cor                text NOT NULL DEFAULT 'cinza',
  padrao             boolean NOT NULL DEFAULT false,
  permite_edicao     boolean NOT NULL DEFAULT true,
  exibir_listagem    boolean NOT NULL DEFAULT true,
  exibir_link        boolean NOT NULL DEFAULT true,
  lanca_estoque      boolean NOT NULL DEFAULT false,
  lanca_financeiro   boolean NOT NULL DEFAULT false,
  nota_servico       text NOT NULL DEFAULT 'nao' CHECK (nota_servico IN ('nao','gerar','emitir')),
  enviar_mensagem    boolean NOT NULL DEFAULT false,
  mensagem_id        uuid REFERENCES os_mensagens(id) ON DELETE SET NULL,
  assinatura         boolean NOT NULL DEFAULT false,
  preencher_saida    boolean NOT NULL DEFAULT false,
  grupos_bloqueados  uuid[] NOT NULL DEFAULT '{}',
  ordem              int NOT NULL DEFAULT 0,
  created_by         uuid,
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);

CREATE TABLE ordens_servico (
  id                    uuid PRIMARY KEY,
  tenant_id             uuid NOT NULL REFERENCES tenants(id),
  loja_id               uuid NOT NULL REFERENCES lojas(id),
  numero                bigint NOT NULL,
  situacao_id           uuid NOT NULL REFERENCES os_situacoes(id),
  cliente_id            uuid NOT NULL REFERENCES pessoas(id),
  vendedor_id           uuid REFERENCES funcionarios(id),
  canal_id              uuid REFERENCES canais_venda(id),
  centro_custo_id       uuid REFERENCES centros_custo(id),
  pedido_id             uuid REFERENCES pedidos(id),
  entrada               timestamptz NOT NULL DEFAULT now(),
  saida                 timestamptz,
  prioridade            text CHECK (prioridade IN ('muito_urgente','urgente','alta','media','baixa')),
  endereco_entrega      jsonb,
  frete                 numeric(14,2) NOT NULL DEFAULT 0,
  outros                numeric(14,2) NOT NULL DEFAULT 0,
  desconto              numeric(14,4) NOT NULL DEFAULT 0,
  desconto_tipo         text NOT NULL DEFAULT 'valor' CHECK (desconto_tipo IN ('valor','percentual')),
  total_produtos        numeric(14,2) NOT NULL DEFAULT 0,
  total_servicos        numeric(14,2) NOT NULL DEFAULT 0,
  total                 numeric(14,2) NOT NULL DEFAULT 0,
  exibir_total          boolean NOT NULL DEFAULT true,
  condicao              text NOT NULL DEFAULT 'avista' CHECK (condicao IN ('sem','avista','parcelado')),
  observacoes           text,
  observacoes_internas  text,
  campos_extras         jsonb NOT NULL DEFAULT '{}',
  token                 text NOT NULL UNIQUE,
  estoque_lancado       boolean NOT NULL DEFAULT false,
  busca                 text NOT NULL DEFAULT '',
  created_by            uuid,
  created_at            timestamptz NOT NULL DEFAULT now(),
  updated_at            timestamptz NOT NULL DEFAULT now(),
  deleted_at            timestamptz,
  UNIQUE (tenant_id, loja_id, numero)
);
CREATE INDEX ON ordens_servico (tenant_id, loja_id, entrada DESC) WHERE deleted_at IS NULL;
CREATE INDEX ON ordens_servico (tenant_id, cliente_id);
CREATE INDEX ON ordens_servico (tenant_id, pedido_id) WHERE pedido_id IS NOT NULL;

CREATE TABLE os_equipamentos (
  tenant_id    uuid NOT NULL REFERENCES tenants(id),
  os_id        uuid NOT NULL REFERENCES ordens_servico(id) ON DELETE CASCADE,
  ordem        int NOT NULL,
  equipamento  text NOT NULL,
  marca        text,
  modelo       text,
  serie        text,
  condicoes    text,
  defeitos     text,
  acessorios   text,
  solucao      text,
  laudo        text,
  termos       text,
  PRIMARY KEY (os_id, ordem)
);

CREATE TABLE os_tecnicos (
  tenant_id       uuid NOT NULL REFERENCES tenants(id),
  os_id           uuid NOT NULL REFERENCES ordens_servico(id) ON DELETE CASCADE,
  funcionario_id  uuid NOT NULL REFERENCES funcionarios(id),
  ordem           int NOT NULL,
  PRIMARY KEY (os_id, funcionario_id)
);
CREATE INDEX ON os_tecnicos (tenant_id, funcionario_id);

CREATE TABLE os_itens (
  tenant_id      uuid NOT NULL REFERENCES tenants(id),
  os_id          uuid NOT NULL REFERENCES ordens_servico(id) ON DELETE CASCADE,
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
  PRIMARY KEY (os_id, ordem)
);
CREATE INDEX ON os_itens (tenant_id, item_id);

CREATE TABLE os_parcelas (
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  os_id       uuid NOT NULL REFERENCES ordens_servico(id) ON DELETE CASCADE,
  numero      int NOT NULL,
  vencimento  date NOT NULL,
  valor       numeric(14,2) NOT NULL,
  forma_id    uuid REFERENCES formas_pagamento(id),
  observacao  text,
  PRIMARY KEY (os_id, numero)
);

CREATE TABLE os_envios (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  os_id       uuid NOT NULL REFERENCES ordens_servico(id) ON DELETE CASCADE,
  canal       text NOT NULL CHECK (canal IN ('email','whatsapp','sms')),
  destino     text NOT NULL,
  assunto     text,
  status      text NOT NULL CHECK (status IN ('enviado','falhou')),
  erro        text,
  automatico  boolean NOT NULL DEFAULT false,
  ator_nome   text,
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON os_envios (tenant_id, os_id, created_at DESC);

CREATE TABLE os_config (
  tenant_id   uuid PRIMARY KEY REFERENCES tenants(id),
  config      jsonb NOT NULL DEFAULT '{}',
  updated_at  timestamptz NOT NULL DEFAULT now()
);

-- a OS movimenta o estoque pela mesma porta do resto
ALTER TABLE estoque_movimentos DROP CONSTRAINT estoque_movimentos_origem_check;
ALTER TABLE estoque_movimentos ADD CONSTRAINT estoque_movimentos_origem_check
  CHECK (origem IN ('saldo_inicial','cadastro','ajuste','zerar','transferencia','compra','estorno_compra','venda','estorno_venda','os','estorno_os'));

-- campos extras de OS
ALTER TABLE campos_extras DROP CONSTRAINT campos_extras_entidade_check;
ALTER TABLE campos_extras ADD CONSTRAINT campos_extras_entidade_check
  CHECK (entidade IN ('cliente','fornecedor','transportadora','funcionario','produto','servico','compra','cotacao','orcamento','venda','lancamento','os'));

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['os_mensagens','os_situacoes','ordens_servico','os_equipamentos','os_tecnicos','os_itens','os_parcelas','os_envios','os_config'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- Cadastros básicos de OS para uma empresa (usado aqui e no cadastro de empresa nova).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_seed_os(t uuid) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  IF EXISTS (SELECT 1 FROM os_situacoes WHERE tenant_id = t) THEN
    RETURN;
  END IF;
  INSERT INTO os_mensagens (id, tenant_id, assunto, corpo_email, corpo_sms, padrao) VALUES
    (gen_random_uuid(), t, 'Sua ordem de serviço nº [codigo]',
     E'Olá [nome_cliente]\nSua ordem de serviço nº [codigo] está [situacao]. Acompanhe pelo link:\n\n[link]',
     'Olá [nome_cliente]! Sua OS [codigo] está [situacao].', true);
  INSERT INTO os_situacoes (id, tenant_id, nome, cor, padrao, exibir_listagem, lanca_estoque, lanca_financeiro, preencher_saida, ordem) VALUES
    (gen_random_uuid(), t, 'Em aberto', 'cinza', true, true, false, false, false, 1),
    (gen_random_uuid(), t, 'Em andamento', 'amarelo', false, true, false, false, false, 2),
    (gen_random_uuid(), t, 'Concretizada', 'verde', false, true, true, true, true, 3),
    (gen_random_uuid(), t, 'Cancelada', 'vermelho', false, false, false, false, false, 4);
  INSERT INTO os_config (tenant_id) VALUES (t) ON CONFLICT DO NOTHING;
END $$;
-- +goose StatementEnd

SELECT app_seed_os(id) FROM tenants;

-- O grupo Vendedor passa a abrir e acompanhar ordens de serviço.
UPDATE grupos_acesso
SET permissoes = permissoes || ARRAY['os.ordens.ver','os.ordens.criar','os.ordens.editar']
WHERE nome = 'Vendedor' AND NOT sistema AND NOT ('os.ordens.ver' = ANY(permissoes));

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE os_config, os_envios, os_parcelas, os_itens, os_tecnicos, os_equipamentos, ordens_servico, os_situacoes, os_mensagens CASCADE;
DROP FUNCTION app_seed_os(uuid);
