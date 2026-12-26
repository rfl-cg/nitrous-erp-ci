-- +goose Up
-- Como as lojas da empresa compartilham a numeração dos documentos (CF-06): "loja" (padrão, uma sequência por loja),
-- "unico" (uma sequência para a empresa toda) ou "cnpj" (lojas com o mesmo CNPJ dividem a sequência). Sem linha = "loja",
-- então nenhuma numeração existente muda. O modo só troca antes da primeira reserva de documentos (a regra fica no service).
CREATE TABLE numeracao_config (
  tenant_id     uuid PRIMARY KEY REFERENCES tenants(id),
  modo          text NOT NULL DEFAULT 'loja' CHECK (modo IN ('loja','unico','cnpj')),
  atualizado_em timestamptz NOT NULL DEFAULT now(),
  atualizado_por uuid
);

ALTER TABLE numeracao_config ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON numeracao_config USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE numeracao_config;
