-- +goose Up
-- FIN-04: cartão de crédito da empresa. O cartão é cadastrado em Financeiro (dia de fechamento, dia de vencimento e limite); as compras e
-- estornos ficam como itens da fatura aberta. Ao fechar, a fatura vira UMA conta a pagar (origem 'fatura_cartao'), com o total dos itens e
-- o vencimento do cartão; pagar essa conta quita a fatura. O item não é um lançamento: a despesa entra na DRE pelo item (competência) e o
-- dinheiro sai pela conta a pagar da fatura (fluxo de caixa), então nada conta duas vezes.
CREATE TABLE cartoes (
  id                 uuid PRIMARY KEY,
  tenant_id          uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  nome               text NOT NULL,
  dia_fechamento     smallint NOT NULL CHECK (dia_fechamento BETWEEN 1 AND 31),
  dia_vencimento     smallint NOT NULL CHECK (dia_vencimento BETWEEN 1 AND 31),
  limite             numeric(14,2) NOT NULL DEFAULT 0 CHECK (limite >= 0),
  loja_id            uuid NOT NULL REFERENCES lojas(id), -- loja do cartão: as compras e a conta a pagar da fatura nascem nela
  conta_pagamento_id uuid REFERENCES contas_bancarias(id),
  ativo              boolean NOT NULL DEFAULT true,
  created_by         uuid,
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);

CREATE INDEX cartoes_loja_idx ON cartoes (tenant_id, loja_id);
CREATE INDEX cartoes_conta_idx ON cartoes (tenant_id, conta_pagamento_id) WHERE conta_pagamento_id IS NOT NULL;

-- Uma fatura por cartão e mês de fechamento (ref = primeiro dia do mês do fechamento).
-- aberta: recebe itens; fechada: já virou conta a pagar (lancamento_id); paga: a conta a pagar foi quitada.
CREATE TABLE cartao_faturas (
  id            uuid PRIMARY KEY,
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  cartao_id     uuid NOT NULL REFERENCES cartoes(id),
  ref           date NOT NULL,
  fechamento    date NOT NULL,
  vencimento    date NOT NULL,
  status        text NOT NULL DEFAULT 'aberta' CHECK (status IN ('aberta','fechada','paga')),
  total         numeric(14,2),
  lancamento_id uuid REFERENCES lancamentos(id),
  fechada_em    timestamptz,
  paga_em       date,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, cartao_id, ref),
  CHECK (status = 'aberta' OR (fechada_em IS NOT NULL AND total IS NOT NULL))
);
CREATE INDEX cartao_faturas_lancamento_idx ON cartao_faturas (tenant_id, lancamento_id) WHERE lancamento_id IS NOT NULL;

-- Compra (natureza 'compra'), estorno (natureza 'estorno', ligado à compra, que abate a despesa) ou crédito (natureza 'credito': o saldo negativo
-- da fatura anterior, que só abate a fatura e não mexe na DRE) na fatura. data = dia da compra; competencia = mês em que a
-- despesa pesa na DRE (cada parcela cai num mês). O parcelamento n/N espalha as parcelas pelas faturas seguintes (grupo_id liga as parcelas).
CREATE TABLE cartao_itens (
  id             uuid PRIMARY KEY,
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  fatura_id      uuid NOT NULL REFERENCES cartao_faturas(id),
  cartao_id      uuid NOT NULL REFERENCES cartoes(id),
  loja_id        uuid NOT NULL REFERENCES lojas(id),
  natureza       text NOT NULL DEFAULT 'compra' CHECK (natureza IN ('compra','estorno','credito')),
  data           date NOT NULL,
  competencia    date NOT NULL,
  descricao      text NOT NULL,
  valor          numeric(14,2) NOT NULL CHECK (valor > 0),
  plano_conta_id uuid NOT NULL REFERENCES plano_contas(id),
  centro_custo_id uuid REFERENCES centros_custo(id),
  pessoa_id      uuid REFERENCES pessoas(id),
  item_origem_id uuid REFERENCES cartao_itens(id), -- estorno: a compra estornada
  credito_de_fatura_id uuid REFERENCES cartao_faturas(id), -- crédito: a fatura de total negativo de onde ele veio
  parcela        smallint NOT NULL DEFAULT 1 CHECK (parcela >= 1),
  parcelas       smallint NOT NULL DEFAULT 1 CHECK (parcelas >= parcela),
  grupo_id       uuid,
  observacao     text,
  created_by     uuid,
  created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX cartao_itens_fatura_idx ON cartao_itens (tenant_id, fatura_id);
CREATE INDEX cartao_itens_competencia_idx ON cartao_itens (tenant_id, competencia);
CREATE INDEX cartao_itens_grupo_idx ON cartao_itens (tenant_id, grupo_id) WHERE grupo_id IS NOT NULL;
-- índices das FKs compostas (tenant_id, coluna): sem filtro, ou só «coluna IS NOT NULL»
CREATE INDEX cartao_itens_cartao_idx ON cartao_itens (tenant_id, cartao_id);
CREATE INDEX cartao_itens_loja_idx ON cartao_itens (tenant_id, loja_id);
CREATE INDEX cartao_itens_plano_idx ON cartao_itens (tenant_id, plano_conta_id);
CREATE INDEX cartao_itens_centro_idx ON cartao_itens (tenant_id, centro_custo_id) WHERE centro_custo_id IS NOT NULL;
CREATE INDEX cartao_itens_pessoa_idx ON cartao_itens (tenant_id, pessoa_id) WHERE pessoa_id IS NOT NULL;
CREATE INDEX cartao_itens_origem_idx ON cartao_itens (tenant_id, item_origem_id) WHERE item_origem_id IS NOT NULL;
CREATE INDEX cartao_itens_credito_idx ON cartao_itens (tenant_id, credito_de_fatura_id) WHERE credito_de_fatura_id IS NOT NULL;

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['cartoes','cartao_faturas','cartao_itens'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- a conta a pagar gerada pela fatura é um lançamento de origem 'fatura_cartao' (lista do lote 38, com «nfse_recebida» da 1501, + a nova origem)
ALTER TABLE lancamentos DROP CONSTRAINT lancamentos_origem_check;
ALTER TABLE lancamentos ADD CONSTRAINT lancamentos_origem_check
  CHECK (origem IN ('manual','venda','compra','transferencia','conta_fixa','devolucao','nota','devolucao_compra','antecipacao_parcial','adiantamento','nfse_recebida','fatura_cartao'));

SELECT app_fk_tenant();

-- +goose Down
DELETE FROM lancamento_baixas WHERE lancamento_id IN (SELECT id FROM lancamentos WHERE origem = 'fatura_cartao');
DELETE FROM lancamento_rateios WHERE lancamento_id IN (SELECT id FROM lancamentos WHERE origem = 'fatura_cartao');
DROP TABLE cartao_itens, cartao_faturas, cartoes;
DELETE FROM lancamentos WHERE origem = 'fatura_cartao';
ALTER TABLE lancamentos DROP CONSTRAINT lancamentos_origem_check;
ALTER TABLE lancamentos ADD CONSTRAINT lancamentos_origem_check
  CHECK (origem IN ('manual','venda','compra','transferencia','conta_fixa','devolucao','nota','devolucao_compra','antecipacao_parcial','adiantamento','nfse_recebida'));
