-- BOL-01: registro de cada envio do boleto ao cliente. A linha nasce «enviando» ANTES do envio (a chave única impede dois envios
-- ao mesmo tempo e uma nova tentativa repetida), vira «enviado» ou «falhou» depois, e serve de cota por hora da empresa.

-- +goose Up
CREATE TABLE boleto_envios (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id      uuid NOT NULL REFERENCES lojas(id),
  boleto_id    uuid NOT NULL REFERENCES boletos(id),
  lancamento_id uuid NOT NULL REFERENCES lancamentos(id),
  canal        text NOT NULL CHECK (canal IN ('email','whatsapp')),
  tentativa    int  NOT NULL CHECK (tentativa >= 1),
  status       text NOT NULL DEFAULT 'enviando' CHECK (status IN ('enviando','enviado','falhou')),
  para         text NOT NULL DEFAULT '',
  erro         text NOT NULL DEFAULT '',
  ator_nome    text NOT NULL DEFAULT '',
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, boleto_id, canal, tentativa)
);
CREATE INDEX boleto_envios_cota ON boleto_envios (tenant_id, created_at DESC);
CREATE TRIGGER boleto_envios_updated_at BEFORE UPDATE ON boleto_envios FOR EACH ROW EXECUTE FUNCTION app_toca_updated_at();
ALTER TABLE boleto_envios ENABLE ROW LEVEL SECURITY;
ALTER TABLE boleto_envios FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON boleto_envios USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE ON boleto_envios TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE boleto_envios;
