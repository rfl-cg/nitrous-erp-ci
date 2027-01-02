-- CT-06 (fase 2): de-para do plano de contas da empresa para o do contador, e as contas de apoio (clientes, fornecedores, receita...).
-- Cada empresa tem o seu; o contador edita pelo portal. Preenche COD_CTA nos SPED e as contas da exportação contábil.
-- +goose Up
CREATE TABLE contab_depara (
  id                uuid PRIMARY KEY,
  tenant_id         uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  origem            text NOT NULL CHECK (origem IN ('plano_conta', 'conta_bancaria')),
  plano_conta_id    uuid REFERENCES plano_contas(id),
  conta_bancaria_id uuid REFERENCES contas_bancarias(id),
  cod_cta           text NOT NULL CHECK (cod_cta <> '' AND length(cod_cta) <= 60),
  nome_cta          text NOT NULL DEFAULT '' CHECK (length(nome_cta) <= 120),
  atualizado_por    text NOT NULL DEFAULT '',
  updated_at        timestamptz NOT NULL DEFAULT now(),
  CHECK ((origem = 'plano_conta' AND plano_conta_id IS NOT NULL AND conta_bancaria_id IS NULL)
      OR (origem = 'conta_bancaria' AND conta_bancaria_id IS NOT NULL AND plano_conta_id IS NULL))
);
CREATE UNIQUE INDEX contab_depara_plano_uq ON contab_depara (tenant_id, plano_conta_id) WHERE plano_conta_id IS NOT NULL;
CREATE UNIQUE INDEX contab_depara_banco_uq ON contab_depara (tenant_id, conta_bancaria_id) WHERE conta_bancaria_id IS NOT NULL;
ALTER TABLE contab_depara ENABLE ROW LEVEL SECURITY;
ALTER TABLE contab_depara FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON contab_depara USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- Contas que não existem no plano da empresa (ela só tem pagamentos e recebimentos): clientes, fornecedores, estoque, impostos a recolher...
CREATE TABLE contab_contas_apoio (
  id             uuid PRIMARY KEY,
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  chave          text NOT NULL CHECK (chave IN ('clientes', 'fornecedores', 'receita_vendas', 'receita_servicos', 'compras_estoque', 'despesas_credito', 'icms_recolher', 'pis_recolher', 'cofins_recolher')),
  cod_cta        text NOT NULL CHECK (cod_cta <> '' AND length(cod_cta) <= 60),
  nome_cta       text NOT NULL DEFAULT '' CHECK (length(nome_cta) <= 120),
  atualizado_por text NOT NULL DEFAULT '',
  updated_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, chave)
);
ALTER TABLE contab_contas_apoio ENABLE ROW LEVEL SECURITY;
ALTER TABLE contab_contas_apoio FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON contab_contas_apoio USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE contab_contas_apoio;
DROP TABLE contab_depara;
