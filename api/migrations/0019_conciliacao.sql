-- +goose Up
-- Conciliação bancária (F-07): cada extrato OFX importado é um lote (extratos); cada movimentação do banco é uma
-- linha (extrato_linhas) que fica pendente, conciliada com um lançamento (dando baixa nele ou ligando-se a uma baixa
-- que já existia) ou ignorada. A chave da linha (FITID, com sufixo se repetir) impede duplicar na reimportação.

CREATE TABLE extratos (
  id              uuid PRIMARY KEY,
  tenant_id       uuid NOT NULL REFERENCES tenants(id),
  loja_id         uuid NOT NULL REFERENCES lojas(id),
  conta_id        uuid NOT NULL REFERENCES contas_bancarias(id),
  arquivo_nome    text NOT NULL,
  formato         text NOT NULL CHECK (formato IN ('sgml','xml')),
  banco           text NOT NULL DEFAULT '',
  conta_ofx       text NOT NULL DEFAULT '',
  periodo_inicio  date NOT NULL,
  periodo_fim     date NOT NULL,
  saldo_final     numeric(14,2),
  saldo_data      date,
  linhas          int NOT NULL DEFAULT 0,
  importado_por   text,
  created_by      uuid,
  created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON extratos (tenant_id, conta_id, created_at DESC);
CREATE INDEX ON extratos (tenant_id, loja_id, periodo_inicio);

CREATE TABLE extrato_linhas (
  id                 uuid PRIMARY KEY,
  tenant_id          uuid NOT NULL REFERENCES tenants(id),
  extrato_id         uuid NOT NULL REFERENCES extratos(id) ON DELETE CASCADE,
  conta_id           uuid NOT NULL REFERENCES contas_bancarias(id),
  chave              text NOT NULL,
  fitid              text NOT NULL DEFAULT '',
  tipo_ofx           text NOT NULL DEFAULT '',
  data               date NOT NULL,
  valor              numeric(14,2) NOT NULL CHECK (valor <> 0),
  descricao          text NOT NULL DEFAULT '',
  documento          text NOT NULL DEFAULT '',
  contraparte_doc    text NOT NULL DEFAULT '',
  situacao           text NOT NULL DEFAULT 'pendente' CHECK (situacao IN ('pendente','conciliada','ignorada')),
  lancamento_id      uuid REFERENCES lancamentos(id),
  baixa_id           uuid REFERENCES lancamento_baixas(id),
  baixa_criada       boolean NOT NULL DEFAULT false,
  lancamento_criado  boolean NOT NULL DEFAULT false,
  regra              text NOT NULL DEFAULT '',
  resolvida_em       timestamptz,
  resolvida_por      text,
  created_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, conta_id, chave),
  CHECK ((situacao = 'conciliada') = (lancamento_id IS NOT NULL)),
  CHECK (baixa_id IS NULL OR situacao = 'conciliada'),
  CHECK (NOT baixa_criada OR baixa_id IS NOT NULL)
);
CREATE INDEX ON extrato_linhas (tenant_id, extrato_id, data, id);
CREATE INDEX ON extrato_linhas (tenant_id, extrato_id) WHERE situacao = 'pendente';
CREATE INDEX ON extrato_linhas (tenant_id, lancamento_id) WHERE lancamento_id IS NOT NULL;
-- uma baixa só pode estar ligada a uma linha do banco
CREATE UNIQUE INDEX extrato_linhas_baixa_uq ON extrato_linhas (tenant_id, baixa_id) WHERE baixa_id IS NOT NULL;

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['extratos','extrato_linhas'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE extrato_linhas, extratos CASCADE;
