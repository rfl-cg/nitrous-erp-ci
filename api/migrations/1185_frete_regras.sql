-- FRT-02: frete próprio da loja (entrega local) por regra: faixa de CEP, cidade (IBGE) ou bairro, com faixa de peso, valor fixo,
-- frete grátis acima de um valor e prazo. Entra na cotação da venda como mais um cotador, ao lado das transportadoras.
-- Sem nenhuma regra ativa o fluxo é o de sempre.

-- +goose Up
CREATE TABLE frete_regras (
  id           uuid PRIMARY KEY,
  tenant_id    uuid NOT NULL REFERENCES tenants(id),
  loja_id      uuid REFERENCES lojas(id),
  nome         text NOT NULL,
  tipo         text NOT NULL CHECK (tipo IN ('cep', 'cidade', 'bairro')),
  cep_de       text,
  cep_ate      text,
  cidade_ibge  text,
  bairro       text,
  peso_ate     numeric(12,3) CHECK (peso_ate IS NULL OR peso_ate > 0),
  valor        numeric(14,2) NOT NULL CHECK (valor >= 0),
  gratis_acima numeric(14,2) CHECK (gratis_acima IS NULL OR gratis_acima > 0),
  prazo_dias   int NOT NULL DEFAULT 0 CHECK (prazo_dias >= 0),
  ordem        int NOT NULL DEFAULT 0,
  ativo        boolean NOT NULL DEFAULT true,
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  CHECK (tipo <> 'cep' OR (cep_de ~ '^[0-9]{8}$' AND cep_ate ~ '^[0-9]{8}$' AND cep_de <= cep_ate)),
  CHECK (tipo <> 'cidade' OR cidade_ibge ~ '^[0-9]{7}$'),
  CHECK (tipo <> 'bairro' OR (cidade_ibge ~ '^[0-9]{7}$' AND bairro IS NOT NULL AND bairro <> ''))
);
CREATE INDEX frete_regras_tenant_idx ON frete_regras (tenant_id, ativo, ordem);
ALTER TABLE frete_regras ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON frete_regras USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON frete_regras TO nitrous_app;
CREATE TRIGGER frete_regras_updated_at BEFORE UPDATE ON frete_regras FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE frete_regras;
