-- CT-05 (fase 2): EFD Contribuições (PIS/Pasep e Cofins). Novo tipo de geração e as regras do bloco F (despesas com direito a crédito).
-- +goose Up
ALTER TABLE contab_geracoes DROP CONSTRAINT contab_geracoes_tipo_check;
ALTER TABLE contab_geracoes ADD CONSTRAINT contab_geracoes_tipo_check CHECK (tipo IN ('exportacao_generica', 'sped_icms_ipi', 'sped_contribuicoes'));

-- Categorias do plano de contas (pagamentos) que geram crédito de PIS/Cofins no F100, com a natureza da base de cálculo (Tabela 4.3.7).
-- A empresa do contador as escolhe ao gerar a EFD Contribuições e a escolha vale para os meses seguintes.
CREATE TABLE contab_contrib_regras (
  id              uuid PRIMARY KEY,
  tenant_id       uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  plano_conta_id  uuid NOT NULL REFERENCES plano_contas(id),
  nat_bc_cred     text NOT NULL CHECK (nat_bc_cred ~ '^(0[1-9]|1[0-8])$'),
  cod_cta         text NOT NULL DEFAULT '',
  created_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, plano_conta_id)
);
ALTER TABLE contab_contrib_regras ENABLE ROW LEVEL SECURITY;
ALTER TABLE contab_contrib_regras FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON contab_contrib_regras USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE contab_contrib_regras;
ALTER TABLE contab_geracoes DROP CONSTRAINT contab_geracoes_tipo_check;
ALTER TABLE contab_geracoes ADD CONSTRAINT contab_geracoes_tipo_check CHECK (tipo IN ('exportacao_generica', 'sped_icms_ipi'));
