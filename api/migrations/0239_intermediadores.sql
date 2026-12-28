-- CV-02: intermediador da transação na NF-e e na NFC-e (NT 2020.006: ide/indIntermed e grupo infIntermed).
-- O cadastro «Intermediadores» (marketplace, plataforma de delivery) fica em Fiscal. A nota guarda o indicador, o vínculo com o
-- cadastro e uma cópia do CNPJ e do identificador usados, para o XML de uma nota emitida não mudar se o cadastro for editado.
-- +goose Up
CREATE TABLE fiscal_intermediadores (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  nome            text NOT NULL,
  cnpj            text NOT NULL CHECK (cnpj ~ '^[0-9A-Z]{12}[0-9]{2}$'),
  id_cad_int_tran text NOT NULL CHECK (char_length(id_cad_int_tran) BETWEEN 2 AND 60),
  canal           text NOT NULL DEFAULT '',
  created_by      uuid,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);
CREATE UNIQUE INDEX fiscal_intermediadores_cnpj_id ON fiscal_intermediadores (tenant_id, cnpj, id_cad_int_tran);
CREATE TRIGGER fiscal_intermediadores_updated_at BEFORE UPDATE ON fiscal_intermediadores FOR EACH ROW EXECUTE FUNCTION app_toca_updated_at();
ALTER TABLE fiscal_intermediadores ENABLE ROW LEVEL SECURITY;
ALTER TABLE fiscal_intermediadores FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON fiscal_intermediadores USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

ALTER TABLE notas_fiscais
  ADD COLUMN ind_intermed smallint CHECK (ind_intermed IN (0, 1)),
  ADD COLUMN intermediador_id uuid REFERENCES fiscal_intermediadores(id) ON DELETE SET NULL,
  ADD COLUMN intermediador_cnpj text NOT NULL DEFAULT '',
  ADD COLUMN id_cad_int_tran text NOT NULL DEFAULT '';

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE notas_fiscais DROP COLUMN id_cad_int_tran, DROP COLUMN intermediador_cnpj, DROP COLUMN intermediador_id, DROP COLUMN ind_intermed;
DROP TABLE fiscal_intermediadores;
