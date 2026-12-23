-- CON-07: exportação contábil nos layouts do Domínio Sistemas e da Alterdata, e o mapeamento do plano de contas.
-- Os dois sistemas pedem o código reduzido (numérico) da conta, o código do histórico padrão e o do centro de custo, que o de-para
-- do CT-06 (COD_CTA do SPED, normalmente a classificação) não guarda. Fica aqui, uma linha por empresa, editada pelo contador.
-- +goose Up
CREATE TABLE contab_layout_config (
  tenant_id      uuid PRIMARY KEY DEFAULT app_tenant() REFERENCES tenants(id),
  usuario        text NOT NULL DEFAULT '' CHECK (length(usuario) <= 40),
  historicos     jsonb NOT NULL DEFAULT '{}',
  filiais        jsonb NOT NULL DEFAULT '{}',
  centros        jsonb NOT NULL DEFAULT '{}',
  reduzidos      jsonb NOT NULL DEFAULT '{}',
  atualizado_por text NOT NULL DEFAULT '',
  updated_at     timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE contab_layout_config ENABLE ROW LEVEL SECURITY;
ALTER TABLE contab_layout_config FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON contab_layout_config USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

ALTER TABLE contab_geracoes DROP CONSTRAINT contab_geracoes_tipo_check;
ALTER TABLE contab_geracoes ADD CONSTRAINT contab_geracoes_tipo_check CHECK (tipo IN ('exportacao_generica', 'sped_icms_ipi', 'sped_contribuicoes', 'exportacao_dominio', 'exportacao_alterdata', 'mapeamento_plano'));

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE contab_geracoes DROP CONSTRAINT contab_geracoes_tipo_check;
ALTER TABLE contab_geracoes ADD CONSTRAINT contab_geracoes_tipo_check CHECK (tipo IN ('exportacao_generica', 'sped_icms_ipi', 'sped_contribuicoes'));
DROP TABLE contab_layout_config;
