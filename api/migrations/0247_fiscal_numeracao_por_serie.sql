-- X-53: o contador de NF-e e NFC-e passa a ser por (loja, modelo, série, ambiente). Antes era um só por ambiente, e trocar de
-- série (ou o «desistir» de um rascunho de outra série) empurrava o número da série nova; alternar o ambiente mexia no outro.
-- Os contadores atuais de fiscal_lojas viram a linha da série configurada em cada ambiente, com o mesmo valor: o próximo número
-- que cada loja receberá não muda. As demais séries já usadas entram com o maior número que têm, para retomar de onde pararam.
-- As colunas antigas de fiscal_lojas (nfe_ultimo etc.) ficam sem uso e saem numa migration futura.
-- +goose Up
CREATE TABLE fiscal_numeracoes (
  tenant_id  uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id    uuid NOT NULL REFERENCES lojas(id) ON DELETE CASCADE,
  modelo     smallint NOT NULL CHECK (modelo IN (55, 65)),
  serie      int NOT NULL CHECK (serie BETWEEN 0 AND 999),
  ambiente   smallint NOT NULL CHECK (ambiente IN (1, 2)),
  ultimo     bigint NOT NULL DEFAULT 0 CHECK (ultimo >= 0),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, loja_id, modelo, serie, ambiente)
);
ALTER TABLE fiscal_numeracoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE fiscal_numeracoes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON fiscal_numeracoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- A série configurada: valor idêntico ao contador de hoje.
INSERT INTO fiscal_numeracoes (tenant_id, loja_id, modelo, serie, ambiente, ultimo)
SELECT tenant_id, loja_id, 55, nfe_serie, 1, nfe_ultimo FROM fiscal_lojas
UNION ALL SELECT tenant_id, loja_id, 55, nfe_serie, 2, nfe_ultimo_homologacao FROM fiscal_lojas
UNION ALL SELECT tenant_id, loja_id, 65, nfce_serie, 1, nfce_ultimo FROM fiscal_lojas
UNION ALL SELECT tenant_id, loja_id, 65, nfce_serie, 2, nfce_ultimo_homologacao FROM fiscal_lojas;

-- Outras séries já usadas: o maior número de nota (própria) ou de faixa inutilizada. Não sobrescreve a série configurada.
INSERT INTO fiscal_numeracoes (tenant_id, loja_id, modelo, serie, ambiente, ultimo)
SELECT tenant_id, loja_id, modelo, serie, ambiente, max(ultimo) FROM (
  SELECT tenant_id, loja_id, modelo, serie, ambiente, numero AS ultimo FROM notas_fiscais
    WHERE deleted_at IS NULL AND origem <> 'importada' AND modelo IN (55, 65)
  UNION ALL
  SELECT tenant_id, loja_id, modelo, serie, ambiente, numero_final FROM fiscal_inutilizacoes WHERE status = 'homologada'
) u GROUP BY tenant_id, loja_id, modelo, serie, ambiente
ON CONFLICT DO NOTHING;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE fiscal_numeracoes;
