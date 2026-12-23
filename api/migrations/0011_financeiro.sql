-- +goose Up
-- Etapa 4, fases F-02 e F-03: base do Financeiro (plano de contas, categorias da DRE, contas bancárias,
-- situações, formas de pagamento estendidas, tabelas de rateio, configurações) e os lançamentos a pagar e
-- a receber (a mesma entidade, nos dois sentidos), com baixas parciais, rateio e contas fixas.
-- Centros de custo, caixas e formas de pagamento já existiam: são estendidos, nunca recriados.

-- Categorias da DRE gerencial (grupos e linhas). Os totalizadores acumulam as linhas acima deles.
CREATE TABLE categorias_dre (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  parent_id   uuid REFERENCES categorias_dre(id),
  nome        text NOT NULL,
  tipo        text NOT NULL CHECK (tipo IN ('receita','despesa','totalizador')),
  padrao      text CHECK (padrao IN ('custo_produtos','juros_recebidos','descontos_recebidos','juros_pagos','descontos_concedidos','tarifas_bancarias')),
  ativo       boolean NOT NULL DEFAULT true,
  ordem       int NOT NULL DEFAULT 0,
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX categorias_dre_nome_uq ON categorias_dre (tenant_id, coalesce(parent_id, '00000000-0000-0000-0000-000000000000'::uuid), lower(nome));
CREATE UNIQUE INDEX categorias_dre_padrao_uq ON categorias_dre (tenant_id, padrao) WHERE padrao IS NOT NULL;

-- Plano de contas (categoria_dre_id vazio = "Não mostrar no DRE"): nível 1 = ramo (1 pagamentos, 2 recebimentos), 2 = conta mãe, 3 = conta (recebe lançamentos).
CREATE TABLE plano_contas (
  id               uuid PRIMARY KEY,
  tenant_id        uuid NOT NULL REFERENCES tenants(id),
  parent_id        uuid REFERENCES plano_contas(id),
  codigo           text NOT NULL,
  nome             text NOT NULL,
  nivel            smallint NOT NULL CHECK (nivel BETWEEN 1 AND 3),
  movimentacao     text NOT NULL CHECK (movimentacao IN ('pagamento','recebimento')),
  categoria_dre_id uuid REFERENCES categorias_dre(id),
  ativo            boolean NOT NULL DEFAULT true,
  sistema          boolean NOT NULL DEFAULT false,
  created_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, codigo)
);
CREATE INDEX ON plano_contas (tenant_id, parent_id);

CREATE TABLE contas_bancarias (
  id                 uuid PRIMARY KEY,
  tenant_id          uuid NOT NULL REFERENCES tenants(id),
  nome               text NOT NULL,
  banco              text NOT NULL DEFAULT '',
  agencia            text NOT NULL DEFAULT '',
  conta              text NOT NULL DEFAULT '',
  modalidade         text NOT NULL DEFAULT 'pj' CHECK (modalidade IN ('pj','pf')),
  codigo_contabil    text NOT NULL DEFAULT '',
  integracao         text NOT NULL DEFAULT 'ofx' CHECK (integracao IN ('ofx','open_finance','nenhuma')),
  pix_tipo           text CHECK (pix_tipo IN ('cpf','cnpj','email','telefone','aleatoria')),
  pix_chave          text NOT NULL DEFAULT '',
  regra_cpf_cnpj     boolean NOT NULL DEFAULT true,
  regra_exata        boolean NOT NULL DEFAULT true,
  regra_aproximada   boolean NOT NULL DEFAULT true,
  regra_descricao    boolean NOT NULL DEFAULT false,
  saldo_inicial      numeric(14,2) NOT NULL DEFAULT 0,
  ativo              boolean NOT NULL DEFAULT true,
  ultima_atualizacao timestamptz,
  created_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);

-- Em quais lojas a conta fica disponível (todas, por padrão).
CREATE TABLE conta_bancaria_lojas (
  tenant_id  uuid NOT NULL REFERENCES tenants(id),
  conta_id   uuid NOT NULL REFERENCES contas_bancarias(id) ON DELETE CASCADE,
  loja_id    uuid NOT NULL REFERENCES lojas(id) ON DELETE CASCADE,
  PRIMARY KEY (conta_id, loja_id)
);

-- Situações do lançamento: "quitado" conta como pago/recebido nos cartões e no fluxo de caixa.
CREATE TABLE situacoes_financeiro (
  id                 uuid PRIMARY KEY,
  tenant_id          uuid NOT NULL REFERENCES tenants(id),
  nome               text NOT NULL,
  cor                text NOT NULL DEFAULT 'cinza',
  padrao             boolean NOT NULL DEFAULT false, -- uma por tipo: pendente (sugerida em lançamento novo) e quitada (usada ao quitar)
  quitado            boolean NOT NULL DEFAULT false,
  permite_edicao     boolean NOT NULL DEFAULT true,
  exibir_listagem    boolean NOT NULL DEFAULT true,
  sistema            boolean NOT NULL DEFAULT false,
  grupos_bloqueados  uuid[] NOT NULL DEFAULT '{}',
  ordem              int NOT NULL DEFAULT 0,
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);

-- Formas de pagamento estendidas. O "tipo" que já existia é a modalidade (só 'dinheiro' dá troco no PDV).
ALTER TABLE formas_pagamento
  ADD COLUMN conta_bancaria_id      uuid REFERENCES contas_bancarias(id),
  ADD COLUMN disponivel_em          text NOT NULL DEFAULT 'pagar_receber' CHECK (disponivel_em IN ('pagar_receber','pagar','receber')),
  ADD COLUMN confirmacao_automatica text NOT NULL DEFAULT 'nunca' CHECK (confirmacao_automatica IN ('nunca','sempre')),
  ADD COLUMN disponivel_pdv         boolean NOT NULL DEFAULT true,
  ADD COLUMN max_parcelas           int NOT NULL DEFAULT 12 CHECK (max_parcelas BETWEEN 1 AND 120),
  ADD COLUMN intervalo_dias         int NOT NULL DEFAULT 30 CHECK (intervalo_dias BETWEEN 1 AND 365),
  ADD COLUMN prazo_primeira_dias    int NOT NULL DEFAULT 0 CHECK (prazo_primeira_dias BETWEEN 0 AND 365),
  ADD COLUMN taxa_banco             numeric(14,2) NOT NULL DEFAULT 0,
  ADD COLUMN taxa_operadora         numeric(7,4) NOT NULL DEFAULT 0,
  ADD COLUMN juros_multa_pct        numeric(7,4) NOT NULL DEFAULT 0,
  ADD COLUMN juros_mora_pct         numeric(7,4) NOT NULL DEFAULT 0,
  ADD COLUMN emite_boleto           boolean NOT NULL DEFAULT false;

-- Tabelas de rateio: divisão pronta de um valor entre planos de contas (e centros de custo). A soma fecha em 100%.
CREATE TABLE tabelas_rateio (
  id             uuid PRIMARY KEY,
  tenant_id      uuid NOT NULL REFERENCES tenants(id),
  nome           text NOT NULL,
  disponivel_em  text NOT NULL DEFAULT 'pagar' CHECK (disponivel_em IN ('pagar','receber','pagar_receber')),
  ativo          boolean NOT NULL DEFAULT true,
  created_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);

CREATE TABLE tabela_rateio_itens (
  tenant_id        uuid NOT NULL REFERENCES tenants(id),
  tabela_id        uuid NOT NULL REFERENCES tabelas_rateio(id) ON DELETE CASCADE,
  ordem            int NOT NULL,
  plano_conta_id   uuid NOT NULL REFERENCES plano_contas(id),
  centro_custo_id  uuid REFERENCES centros_custo(id),
  percentual       numeric(8,4) NOT NULL CHECK (percentual > 0 AND percentual <= 100),
  PRIMARY KEY (tabela_id, ordem)
);

CREATE TABLE financeiro_config (
  tenant_id   uuid PRIMARY KEY REFERENCES tenants(id),
  config      jsonb NOT NULL DEFAULT '{}',
  updated_at  timestamptz NOT NULL DEFAULT now()
);

-- Contas fixas (só a pagar): geram um lançamento a cada ocorrência, "gerar_dias_antes" dias antes do vencimento.
CREATE TABLE contas_fixas (
  id                  uuid PRIMARY KEY,
  tenant_id           uuid NOT NULL REFERENCES tenants(id),
  loja_id             uuid NOT NULL REFERENCES lojas(id),
  descricao           text NOT NULL,
  competencia         date NOT NULL,
  valor               numeric(14,2) NOT NULL CHECK (valor > 0),
  desconto            numeric(14,2) NOT NULL DEFAULT 0,
  juros               numeric(14,2) NOT NULL DEFAULT 0,
  pessoa_id           uuid REFERENCES pessoas(id),
  funcionario_id      uuid REFERENCES funcionarios(id),
  plano_conta_id      uuid NOT NULL REFERENCES plano_contas(id),
  centro_custo_id     uuid REFERENCES centros_custo(id),
  forma_pagamento_id  uuid NOT NULL REFERENCES formas_pagamento(id),
  conta_bancaria_id   uuid NOT NULL REFERENCES contas_bancarias(id),
  intervalo           int NOT NULL DEFAULT 1 CHECK (intervalo BETWEEN 1 AND 365),
  unidade             text NOT NULL DEFAULT 'mes' CHECK (unidade IN ('dia','semana','mes','ano')),
  primeiro_vencimento date NOT NULL,
  proximo_vencimento  date NOT NULL,
  gerar_dias_antes    int NOT NULL DEFAULT 5 CHECK (gerar_dias_antes BETWEEN 0 AND 90),
  repeticao           text NOT NULL DEFAULT 'sempre' CHECK (repeticao IN ('sempre','vezes','ate')),
  repeticao_vezes     int CHECK (repeticao_vezes > 0),
  repeticao_ate       date,
  gerados             int NOT NULL DEFAULT 0,
  situacao            text NOT NULL DEFAULT 'ativa' CHECK (situacao IN ('ativa','pausada','encerrada')),
  observacao          text,
  deleted_at          timestamptz,
  created_by          uuid,
  created_at          timestamptz NOT NULL DEFAULT now(),
  updated_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON contas_fixas (tenant_id, loja_id, situacao) WHERE deleted_at IS NULL;

-- Lançamento financeiro: conta a pagar ou a receber. Cada parcela é um lançamento (mesmo grupo_id).
-- total = valor + juros - desconto; saldo = total - valor_pago (soma das baixas não estornadas).
CREATE TABLE lancamentos (
  id                  uuid PRIMARY KEY,
  tenant_id           uuid NOT NULL REFERENCES tenants(id),
  loja_id             uuid NOT NULL REFERENCES lojas(id),
  numero              bigint NOT NULL,
  tipo                text NOT NULL CHECK (tipo IN ('pagar','receber')),
  descricao           text NOT NULL,
  competencia         date NOT NULL,
  vencimento          date NOT NULL,
  valor               numeric(14,2) NOT NULL CHECK (valor > 0),
  desconto            numeric(14,2) NOT NULL DEFAULT 0 CHECK (desconto >= 0),
  juros               numeric(14,2) NOT NULL DEFAULT 0 CHECK (juros >= 0),
  valor_pago          numeric(14,2) NOT NULL DEFAULT 0,
  data_baixa          date,
  pessoa_id           uuid REFERENCES pessoas(id),
  funcionario_id      uuid REFERENCES funcionarios(id),
  plano_conta_id      uuid NOT NULL REFERENCES plano_contas(id),
  centro_custo_id     uuid REFERENCES centros_custo(id),
  forma_pagamento_id  uuid NOT NULL REFERENCES formas_pagamento(id),
  conta_bancaria_id   uuid NOT NULL REFERENCES contas_bancarias(id),
  situacao_id         uuid NOT NULL REFERENCES situacoes_financeiro(id),
  parcela             int NOT NULL DEFAULT 1,
  parcelas            int NOT NULL DEFAULT 1,
  grupo_id            uuid,
  origem              text NOT NULL DEFAULT 'manual' CHECK (origem IN ('manual','venda','compra','caixa','transferencia','conta_fixa')),
  origem_id           uuid,
  conta_fixa_id       uuid REFERENCES contas_fixas(id),
  transferencia_id    uuid,
  nfe                 text,
  nfse                text,
  observacao          text,
  campos_extras       jsonb NOT NULL DEFAULT '{}',
  cancelado_em        timestamptz,
  deleted_at          timestamptz,
  created_by          uuid,
  created_at          timestamptz NOT NULL DEFAULT now(),
  updated_at          timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, loja_id, numero),
  CHECK (pessoa_id IS NULL OR funcionario_id IS NULL)
);
CREATE INDEX lancamentos_lista_idx ON lancamentos (tenant_id, loja_id, tipo, vencimento) WHERE deleted_at IS NULL;
CREATE INDEX lancamentos_origem_idx ON lancamentos (tenant_id, origem, origem_id) WHERE origem_id IS NOT NULL;
CREATE INDEX lancamentos_grupo_idx ON lancamentos (tenant_id, grupo_id) WHERE grupo_id IS NOT NULL;
CREATE UNIQUE INDEX lancamentos_conta_fixa_uq ON lancamentos (conta_fixa_id, vencimento) WHERE conta_fixa_id IS NOT NULL AND deleted_at IS NULL;

-- Baixas (pagamentos e recebimentos) de um lançamento. Parcial: o saldo continua em aberto no mesmo lançamento.
-- "valor" abate o saldo; juros, multa, desconto e tarifa só mexem no dinheiro que sai ou entra na conta.
CREATE TABLE lancamento_baixas (
  id             uuid PRIMARY KEY,
  tenant_id      uuid NOT NULL REFERENCES tenants(id),
  lancamento_id  uuid NOT NULL REFERENCES lancamentos(id) ON DELETE CASCADE,
  data           date NOT NULL,
  valor          numeric(14,2) NOT NULL CHECK (valor > 0),
  juros          numeric(14,2) NOT NULL DEFAULT 0 CHECK (juros >= 0),
  multa          numeric(14,2) NOT NULL DEFAULT 0 CHECK (multa >= 0),
  desconto       numeric(14,2) NOT NULL DEFAULT 0 CHECK (desconto >= 0),
  tarifa         numeric(14,2) NOT NULL DEFAULT 0 CHECK (tarifa >= 0),
  forma_id       uuid REFERENCES formas_pagamento(id),
  conta_id       uuid REFERENCES contas_bancarias(id),
  observacao     text,
  ator_nome      text,
  estornada_em   timestamptz,
  estornada_por  text,
  created_by     uuid,
  created_at     timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX ON lancamento_baixas (tenant_id, lancamento_id, created_at);
CREATE INDEX ON lancamento_baixas (tenant_id, conta_id) WHERE estornada_em IS NULL;

-- Rateio do lançamento entre planos de contas e centros de custo (só existe quando o usuário rateia).
CREATE TABLE lancamento_rateios (
  tenant_id        uuid NOT NULL REFERENCES tenants(id),
  lancamento_id    uuid NOT NULL REFERENCES lancamentos(id) ON DELETE CASCADE,
  ordem            int NOT NULL,
  plano_conta_id   uuid NOT NULL REFERENCES plano_contas(id),
  centro_custo_id  uuid REFERENCES centros_custo(id),
  percentual       numeric(8,4) NOT NULL CHECK (percentual > 0 AND percentual <= 100),
  valor            numeric(14,2) NOT NULL,
  PRIMARY KEY (lancamento_id, ordem)
);

-- campos extras e modelos de e-mail também valem para o Financeiro
ALTER TABLE campos_extras DROP CONSTRAINT campos_extras_entidade_check;
ALTER TABLE campos_extras ADD CONSTRAINT campos_extras_entidade_check
  CHECK (entidade IN ('cliente','fornecedor','transportadora','funcionario','produto','servico','compra','cotacao','orcamento','venda','lancamento'));
ALTER TABLE modelos_email DROP CONSTRAINT modelos_email_modelo_check;
ALTER TABLE modelos_email ADD CONSTRAINT modelos_email_modelo_check CHECK (modelo IN ('cotacao','compra','boleto','link_pagamento'));

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['categorias_dre','plano_contas','contas_bancarias','conta_bancaria_lojas','situacoes_financeiro','tabelas_rateio','tabela_rateio_itens',
    'financeiro_config','contas_fixas','lancamentos','lancamento_baixas','lancamento_rateios'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- Cadastros básicos do Financeiro para uma empresa (usado aqui e no cadastro de empresa nova).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_seed_financeiro(t uuid) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
  g record;
  r record;
  gid uuid;
  seq int := 0;
  conta uuid := gen_random_uuid();
BEGIN
  IF EXISTS (SELECT 1 FROM situacoes_financeiro WHERE tenant_id = t) THEN
    RETURN;
  END IF;

  INSERT INTO situacoes_financeiro (id, tenant_id, nome, cor, padrao, quitado, sistema, ordem) VALUES
    (gen_random_uuid(), t, 'Em aberto', 'roxo', true, false, true, 1),
    (gen_random_uuid(), t, 'Confirmado', 'verde', true, true, true, 2);

  INSERT INTO contas_bancarias (id, tenant_id, nome) VALUES (conta, t, 'Conta bancária');
  INSERT INTO conta_bancaria_lojas (tenant_id, conta_id, loja_id) SELECT t, conta, id FROM lojas WHERE tenant_id = t;

  INSERT INTO modelos_email (id, tenant_id, modelo, assunto, corpo) VALUES
    (gen_random_uuid(), t, 'boleto', 'Boleto bancário nº [codigo] - vencimento [vencimento]',
     E'Olá, [cliente]!\n\nSegue o boleto nº [codigo], no valor de R$ [valor], com vencimento em [vencimento].\n\n[link]\n\nObrigado,\n[empresa]'),
    (gen_random_uuid(), t, 'link_pagamento', 'Link de pagamento nº [codigo]',
     E'Olá, [cliente]!\n\nPague o valor de R$ [valor] (vencimento [vencimento]) pelo link abaixo:\n\n[link]\n\nObrigado,\n[empresa]')
  ON CONFLICT DO NOTHING;
  INSERT INTO financeiro_config (tenant_id) VALUES (t) ON CONFLICT DO NOTHING;

  -- Categorias da DRE: grupos de nível 1 (na ordem da DRE) e as linhas dentro deles.
  FOR g IN SELECT * FROM (VALUES
    (1, 'Receita bruta', 'receita'), (2, 'Deduções', 'despesa'), (3, 'Receita líquida', 'totalizador'),
    (4, 'Custos operacionais', 'despesa'), (5, 'Despesas operacionais', 'despesa'), (6, 'Lucro operacional', 'totalizador'),
    (7, 'Receitas financeiras', 'receita'), (8, 'Despesas financeiras', 'despesa'), (9, 'Outras receitas', 'receita'),
    (10, 'Outras despesas', 'despesa'), (11, 'Lucro/prejuízo', 'totalizador')) AS v(n, nome, tipo)
  LOOP
    gid := gen_random_uuid();
    INSERT INTO categorias_dre (id, tenant_id, nome, tipo, ordem) VALUES (gid, t, g.nome, g.tipo, g.n * 100);
    seq := 0;
    FOR r IN SELECT * FROM (VALUES
      (1, 'Receitas de vendas', 'receita', NULL), (2, 'Impostos sobre vendas', 'despesa', NULL),
      (2, 'Comissões sobre vendas', 'despesa', NULL), (2, 'Devolução de vendas', 'despesa', NULL),
      (4, 'Custo dos produtos vendidos', 'despesa', 'custo_produtos'),
      (5, 'Despesas administrativas', 'despesa', NULL), (5, 'Despesas operacionais', 'despesa', NULL), (5, 'Despesas comerciais', 'despesa', NULL),
      (7, 'Rendimentos financeiros', 'receita', NULL), (7, 'Juros/multas recebidos', 'receita', 'juros_recebidos'),
      (7, 'Descontos recebidos', 'receita', 'descontos_recebidos'),
      (8, 'Empréstimos e dívidas', 'despesa', NULL), (8, 'Juros/multas pagos', 'despesa', 'juros_pagos'),
      (8, 'Descontos concedidos', 'despesa', 'descontos_concedidos'), (8, 'Taxas/tarifas bancárias', 'despesa', 'tarifas_bancarias'),
      (9, 'Outras receitas', 'receita', NULL), (10, 'Outras despesas', 'despesa', NULL)) AS v(grupo, nome, tipo, padrao)
      WHERE v.grupo = g.n
    LOOP
      seq := seq + 1;
      INSERT INTO categorias_dre (id, tenant_id, parent_id, nome, tipo, padrao, ordem) VALUES (gen_random_uuid(), t, gid, r.nome, r.tipo, r.padrao, g.n * 100 + seq);
    END LOOP;
  END LOOP;

  -- Plano de contas de fábrica: 1 = pagamentos, 2 = recebimentos.
  INSERT INTO plano_contas (id, tenant_id, codigo, nome, nivel, movimentacao, sistema) VALUES
    (gen_random_uuid(), t, '1', 'Pagamentos', 1, 'pagamento', true), (gen_random_uuid(), t, '2', 'Recebimentos', 1, 'recebimento', true);
  INSERT INTO plano_contas (id, tenant_id, codigo, nome, nivel, movimentacao, sistema)
  SELECT gen_random_uuid(), t, v.codigo, v.nome, 2, CASE WHEN v.codigo LIKE '1.%' THEN 'pagamento' ELSE 'recebimento' END, true
  FROM (VALUES ('1.1', 'Despesas administrativas e comerciais'), ('1.2', 'Despesas de produtos vendidos'), ('1.3', 'Despesas financeiras'),
    ('1.4', 'Investimentos'), ('1.5', 'Outras despesas'), ('2.1', 'Receitas de vendas'), ('2.2', 'Receitas financeiras'), ('2.3', 'Outras receitas')) AS v(codigo, nome);
  INSERT INTO plano_contas (id, tenant_id, codigo, nome, nivel, movimentacao, categoria_dre_id, sistema)
  SELECT gen_random_uuid(), t, v.codigo, v.nome, 3, CASE WHEN v.codigo LIKE '1.%' THEN 'pagamento' ELSE 'recebimento' END,
    (SELECT c.id FROM categorias_dre c WHERE c.tenant_id = t AND c.parent_id IS NOT NULL AND c.nome = v.dre), v.sistema
  FROM (VALUES
    ('1.1.1', 'Aluguel', 'Despesas administrativas', false), ('1.1.2', 'Assessorias e associações', 'Despesas administrativas', false),
    ('1.1.3', 'Cartório', 'Despesas administrativas', false), ('1.1.4', 'Combustível e translados', 'Despesas operacionais', false),
    ('1.1.5', 'Confraternizações', 'Despesas administrativas', false), ('1.1.6', 'Contabilidade', 'Despesas administrativas', false),
    ('1.1.7', 'Correios', 'Despesas administrativas', false), ('1.1.8', 'Cursos e treinamentos', 'Despesas administrativas', false),
    ('1.1.9', 'Distribuição de lucros', 'Outras despesas', false), ('1.1.10', 'Empréstimos', NULL, false),
    ('1.1.11', 'Salários', 'Despesas administrativas', false), ('1.1.12', '13º salário', 'Despesas administrativas', false),
    ('1.1.13', 'FGTS', 'Despesas administrativas', false), ('1.1.14', 'INSS', 'Despesas administrativas', false),
    ('1.1.15', 'Vale transporte e alimentação', 'Despesas administrativas', false), ('1.1.16', 'Energia elétrica', 'Despesas administrativas', false),
    ('1.1.17', 'Água e esgoto', 'Despesas administrativas', false), ('1.1.18', 'Internet e telefone', 'Despesas administrativas', false),
    ('1.1.19', 'Material de escritório', 'Despesas administrativas', false), ('1.1.20', 'Manutenção e reparos', 'Despesas operacionais', false),
    ('1.1.21', 'Marketing e propaganda', 'Despesas comerciais', false), ('1.1.22', 'Impostos e taxas', 'Despesas administrativas', false),
    ('1.2.1', 'Comissão de vendedores', 'Comissões sobre vendas', true), ('1.2.2', 'Compras', 'Custo dos produtos vendidos', true),
    ('1.2.3', 'Fretes e logística', 'Despesas operacionais', false),
    ('1.3.1', 'Juros e multas pagos', 'Juros/multas pagos', true), ('1.3.2', 'Descontos concedidos', 'Descontos concedidos', true),
    ('1.3.3', 'Taxas e tarifas bancárias', 'Taxas/tarifas bancárias', true), ('1.3.4', 'Empréstimos e financiamentos', 'Empréstimos e dívidas', false),
    ('1.4.1', 'Investimentos em equipamentos', NULL, false),
    ('1.5.1', 'Outras despesas', 'Outras despesas', false), ('1.5.2', 'Ajuste de caixa', 'Outras despesas', true),
    ('2.1.1', 'Vendas de produtos', 'Receitas de vendas', true), ('2.1.2', 'Vendas no balcão', 'Receitas de vendas', true),
    ('2.1.3', 'Prestações de serviços', 'Receitas de vendas', false), ('2.1.4', 'Contratos de serviços', 'Receitas de vendas', false),
    ('2.1.5', 'Locação de equipamentos', 'Receitas de vendas', false),
    ('2.2.1', 'Aplicações financeiras', 'Rendimentos financeiros', false), ('2.2.2', 'Juros e multas recebidos', 'Juros/multas recebidos', true),
    ('2.2.3', 'Descontos recebidos', 'Descontos recebidos', true),
    ('2.3.1', 'Ajuste de caixa', 'Outras receitas', true), ('2.3.2', 'Devolução de adiantamento', 'Outras receitas', false)
  ) AS v(codigo, nome, dre, sistema);
  UPDATE plano_contas c SET parent_id = p.id FROM plano_contas p
  WHERE c.tenant_id = t AND p.tenant_id = t AND c.nivel > 1 AND p.codigo = regexp_replace(c.codigo, '\.[0-9]+$', '');
END $$;
-- +goose StatementEnd

SELECT app_seed_financeiro(id) FROM tenants;

-- Quem já podia ver compras ou vendas continua vendo o que precisa; o Financeiro é liberado por grupo (financeiro.*).

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE modelos_email DROP CONSTRAINT modelos_email_modelo_check;
DELETE FROM modelos_email WHERE modelo IN ('boleto','link_pagamento');
ALTER TABLE modelos_email ADD CONSTRAINT modelos_email_modelo_check CHECK (modelo IN ('cotacao','compra'));
DELETE FROM campos_extras WHERE entidade = 'lancamento';
ALTER TABLE campos_extras DROP CONSTRAINT campos_extras_entidade_check;
ALTER TABLE campos_extras ADD CONSTRAINT campos_extras_entidade_check
  CHECK (entidade IN ('cliente','fornecedor','transportadora','funcionario','produto','servico','compra','cotacao','orcamento','venda'));
DROP TABLE lancamento_rateios, lancamento_baixas, lancamentos, contas_fixas, financeiro_config, tabela_rateio_itens, tabelas_rateio CASCADE;
ALTER TABLE formas_pagamento DROP COLUMN conta_bancaria_id, DROP COLUMN disponivel_em, DROP COLUMN confirmacao_automatica, DROP COLUMN disponivel_pdv,
  DROP COLUMN max_parcelas, DROP COLUMN intervalo_dias, DROP COLUMN prazo_primeira_dias, DROP COLUMN taxa_banco, DROP COLUMN taxa_operadora,
  DROP COLUMN juros_multa_pct, DROP COLUMN juros_mora_pct, DROP COLUMN emite_boleto;
DROP TABLE situacoes_financeiro, conta_bancaria_lojas, contas_bancarias, plano_contas, categorias_dre CASCADE;
DROP FUNCTION app_seed_financeiro(uuid);
