-- +goose Up
-- VC-03: perfis salvos de percentuais da Conta da venda no campo (ICMS, PIS/COFINS, comissão...), um conjunto por pessoa.
-- São da pessoa e valem em qualquer aparelho dela (decisão registrada em PENDENCIAS.md). O isolamento entre empresas é por RLS;
-- o isolamento entre pessoas da mesma empresa é do service (WHERE user_id = principal). Só quem tem relatorios.custos.ver usa.
CREATE TABLE campo_perfis_percentuais (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  user_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  nome        text NOT NULL CHECK (char_length(btrim(nome)) BETWEEN 1 AND 40),
  itens       jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(itens) = 'array'),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX campo_perfis_percentuais_nome_uq ON campo_perfis_percentuais (tenant_id, user_id, lower(nome));
CREATE INDEX campo_perfis_percentuais_user_idx ON campo_perfis_percentuais (tenant_id, user_id);

ALTER TABLE campo_perfis_percentuais ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON campo_perfis_percentuais USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON campo_perfis_percentuais TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE campo_perfis_percentuais;
