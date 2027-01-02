-- +goose Up
-- Etapa 4, F-06: boletos por arquivo CNAB 240/400, com remessa e retorno manuais (sem gateway).
-- O boleto nasce de um lançamento a receber cuja forma de pagamento emite boletos; a remessa leva os boletos ao
-- banco pelo internet banking e o retorno baixa os lançamentos pelo mesmo service de baixa do Financeiro.

-- Configuração do boleto por forma de pagamento (banco, layout, carteira, convênio e instruções). Juros e multa
-- continuam na própria forma (juros_mora_pct e juros_multa_pct).
CREATE TABLE boleto_configuracoes (
  id                 uuid PRIMARY KEY,
  tenant_id          uuid NOT NULL REFERENCES tenants(id),
  forma_pagamento_id uuid NOT NULL REFERENCES formas_pagamento(id) ON DELETE CASCADE,
  conta_bancaria_id  uuid NOT NULL REFERENCES contas_bancarias(id),
  banco              text NOT NULL CHECK (banco ~ '^[0-9]{3}$'),
  formato            text NOT NULL CHECK (formato IN ('cnab240','cnab400')),
  carteira           text NOT NULL DEFAULT '',
  variacao           text NOT NULL DEFAULT '',
  convenio           text NOT NULL DEFAULT '',
  especie            text NOT NULL DEFAULT 'DM' CHECK (especie IN ('DM','DS','NP','RC')),
  aceite             boolean NOT NULL DEFAULT false,
  dias_protesto      int NOT NULL DEFAULT 0 CHECK (dias_protesto BETWEEN 0 AND 99),
  instrucao1         text NOT NULL DEFAULT '',
  instrucao2         text NOT NULL DEFAULT '',
  updated_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE (forma_pagamento_id)
);

-- Boleto: um por lançamento a receber ativo. Banco, layout, carteira e convênio ficam gravados no boleto, para que
-- mudar a configuração depois não altere o que já foi emitido. "escopo" é a numeração do banco (BB: convênio; Bradesco
-- e Itaú: agência, conta e carteira, sem zeros à esquerda): o nosso número só é único dentro dele.
CREATE TABLE boletos (
  id                 uuid PRIMARY KEY,
  tenant_id          uuid NOT NULL REFERENCES tenants(id),
  loja_id            uuid NOT NULL REFERENCES lojas(id),
  lancamento_id      uuid NOT NULL REFERENCES lancamentos(id),
  forma_pagamento_id uuid NOT NULL REFERENCES formas_pagamento(id),
  conta_bancaria_id  uuid NOT NULL REFERENCES contas_bancarias(id),
  banco              text NOT NULL,
  formato            text NOT NULL,
  carteira           text NOT NULL,
  convenio           text NOT NULL DEFAULT '',
  escopo             text NOT NULL,
  sequencial         bigint NOT NULL CHECK (sequencial > 0),
  nosso_numero       text NOT NULL,
  nosso_impresso     text NOT NULL,
  nosso_chave        text NOT NULL,
  numero_documento   text NOT NULL,
  emissao            date NOT NULL,
  vencimento         date NOT NULL,
  valor              numeric(14,2) NOT NULL CHECK (valor > 0),
  codigo_barras      text NOT NULL,
  linha_digitavel    text NOT NULL,
  situacao           text NOT NULL DEFAULT 'nao_enviado' CHECK (situacao IN ('nao_enviado','enviado','pago','cancelado','protestado','rejeitado')),
  motivo             text NOT NULL DEFAULT '',
  instrucao          text CHECK (instrucao IN ('baixa','protesto')), -- pendente: vai na próxima remessa
  enviado_em         timestamptz,
  confirmado_em      timestamptz,
  pago_em            date,
  valor_pago         numeric(14,2),
  created_by         uuid,
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, escopo, sequencial),
  UNIQUE (tenant_id, escopo, nosso_chave)
);
CREATE UNIQUE INDEX boletos_ativo_uq ON boletos (tenant_id, lancamento_id) WHERE situacao NOT IN ('cancelado','rejeitado');
CREATE INDEX boletos_lista_idx ON boletos (tenant_id, loja_id, vencimento);
CREATE INDEX boletos_lancamento_idx ON boletos (tenant_id, lancamento_id);

-- Remessas geradas (o arquivo fica guardado para baixar de novo) e o que entrou em cada uma.
CREATE TABLE boleto_remessas (
  id                 uuid PRIMARY KEY,
  tenant_id          uuid NOT NULL REFERENCES tenants(id),
  loja_id            uuid NOT NULL REFERENCES lojas(id),
  forma_pagamento_id uuid NOT NULL REFERENCES formas_pagamento(id),
  conta_bancaria_id  uuid NOT NULL REFERENCES contas_bancarias(id),
  banco              text NOT NULL,
  formato            text NOT NULL,
  escopo             text NOT NULL,
  numero             int NOT NULL CHECK (numero > 0),
  arquivo_nome       text NOT NULL,
  conteudo           text NOT NULL,
  sha256             text NOT NULL,
  quantidade         int NOT NULL,
  valor_total        numeric(14,2) NOT NULL,
  ator_nome          text,
  created_by         uuid,
  created_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, escopo, numero)
);
CREATE INDEX ON boleto_remessas (tenant_id, loja_id, created_at DESC);

CREATE TABLE boleto_remessa_itens (
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  remessa_id  uuid NOT NULL REFERENCES boleto_remessas(id) ON DELETE CASCADE,
  ordem       int NOT NULL,
  boleto_id   uuid NOT NULL REFERENCES boletos(id),
  movimento   text NOT NULL CHECK (movimento IN ('entrada','baixa','protesto')),
  valor       numeric(14,2) NOT NULL,
  PRIMARY KEY (remessa_id, ordem)
);
CREATE INDEX ON boleto_remessa_itens (tenant_id, boleto_id);

-- Retornos importados. O hash do arquivo é único por empresa: o mesmo arquivo não entra duas vezes.
-- "conferencia" = lido e ainda não baixado; "processado" = nada mais a baixar nele.
CREATE TABLE boleto_retornos (
  id                 uuid PRIMARY KEY,
  tenant_id          uuid NOT NULL REFERENCES tenants(id),
  loja_id            uuid NOT NULL REFERENCES lojas(id),
  forma_pagamento_id uuid NOT NULL REFERENCES formas_pagamento(id),
  banco              text NOT NULL,
  formato            text NOT NULL,
  arquivo_nome       text NOT NULL,
  sha256             text NOT NULL,
  conteudo           text NOT NULL,
  numero_arquivo     int NOT NULL DEFAULT 0,
  data_arquivo       date,
  empresa            text NOT NULL DEFAULT '',
  status             text NOT NULL DEFAULT 'conferencia' CHECK (status IN ('conferencia','processado')),
  processado_em      timestamptz,
  ator_nome          text,
  created_by         uuid,
  created_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, sha256)
);
CREATE INDEX ON boleto_retornos (tenant_id, loja_id, created_at DESC);

CREATE TABLE boleto_retorno_itens (
  id               uuid PRIMARY KEY,
  tenant_id        uuid NOT NULL REFERENCES tenants(id),
  retorno_id       uuid NOT NULL REFERENCES boleto_retornos(id) ON DELETE CASCADE,
  ordem            int NOT NULL,
  linha            int NOT NULL,
  nosso_numero     text NOT NULL,
  seu_numero       text NOT NULL DEFAULT '',
  codigo           text NOT NULL,
  tipo             text NOT NULL CHECK (tipo IN ('confirmada','rejeitada','liquidada','baixada','protestada','outra')),
  descricao        text NOT NULL DEFAULT '',
  motivo           text NOT NULL DEFAULT '',
  data_ocorrencia  date,
  data_credito     date,
  vencimento       date,
  valor_titulo     numeric(14,2) NOT NULL DEFAULT 0,
  valor_pago       numeric(14,2) NOT NULL DEFAULT 0,
  juros            numeric(14,2) NOT NULL DEFAULT 0,
  desconto         numeric(14,2) NOT NULL DEFAULT 0,
  abatimento       numeric(14,2) NOT NULL DEFAULT 0,
  tarifa           numeric(14,2) NOT NULL DEFAULT 0,
  boleto_id        uuid REFERENCES boletos(id),
  resultado        text NOT NULL DEFAULT 'pendente' CHECK (resultado IN ('pendente','baixado','atualizado','ignorado','nao_encontrado','ja_baixado','erro')),
  mensagem         text NOT NULL DEFAULT '',
  baixa_id         uuid REFERENCES lancamento_baixas(id),
  UNIQUE (retorno_id, ordem)
);
CREATE INDEX ON boleto_retorno_itens (tenant_id, boleto_id);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['boleto_configuracoes','boletos','boleto_remessas','boleto_remessa_itens','boleto_retornos','boleto_retorno_itens'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE boleto_retorno_itens, boleto_retornos, boleto_remessa_itens, boleto_remessas, boletos, boleto_configuracoes CASCADE;
