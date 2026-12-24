-- +goose Up
-- F-20: cobranças Pix dinâmicas (cob) de uma conta a receber e o registro dos avisos (webhook) do banco.
CREATE TABLE banco_api_pix (
  id                uuid PRIMARY KEY,
  tenant_id         uuid NOT NULL REFERENCES tenants(id),
  loja_id           uuid NOT NULL REFERENCES lojas(id),
  conexao_id        uuid NOT NULL REFERENCES banco_api_conexoes(id),
  conta_bancaria_id uuid NOT NULL REFERENCES contas_bancarias(id),
  lancamento_id     uuid NOT NULL REFERENCES lancamentos(id),
  txid              text NOT NULL CHECK (txid ~ '^[a-zA-Z0-9]{26,35}$'),
  valor             numeric(14,2) NOT NULL CHECK (valor > 0),
  situacao          text NOT NULL DEFAULT 'ativa' CHECK (situacao IN ('ativa','paga','expirada','cancelada')),
  copia_e_cola      text NOT NULL,
  expira_em         timestamptz NOT NULL,
  pago_em           date,
  valor_pago        numeric(14,2),
  end_to_end        text NOT NULL DEFAULT '',
  baixa_id          uuid REFERENCES lancamento_baixas(id),
  created_by        uuid,
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, txid)
);
CREATE INDEX banco_api_pix_lanc_idx ON banco_api_pix (tenant_id, lancamento_id);
CREATE INDEX banco_api_pix_abertas_idx ON banco_api_pix (tenant_id, conexao_id) WHERE situacao = 'ativa';

-- Cada aviso do banco entra uma vez (chave única por empresa): reenviar o mesmo aviso não baixa de novo. "falsificado" =
-- o banco não confirmou ao ser consultado; nada foi baixado.
CREATE TABLE banco_api_eventos (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  conexao_id  uuid NOT NULL REFERENCES banco_api_conexoes(id),
  chave       text NOT NULL,
  tipo        text NOT NULL CHECK (tipo IN ('boleto','pix')),
  resultado   text NOT NULL CHECK (resultado IN ('baixado','conferencia','ignorado','nao_confirmado','nao_encontrado','erro')),
  mensagem    text NOT NULL DEFAULT '',
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, chave)
);
CREATE INDEX banco_api_eventos_lista_idx ON banco_api_eventos (tenant_id, conexao_id, created_at DESC);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['banco_api_pix','banco_api_eventos'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
    EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO nitrous_app', t);
  END LOOP;
END $$;
-- +goose StatementEnd

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE banco_api_eventos, banco_api_pix;
