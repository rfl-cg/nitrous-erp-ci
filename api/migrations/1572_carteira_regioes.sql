-- +goose Up
-- CRM-G02 (carteira e territórios): regiões por cidade, bairro ou faixa de CEP, cada uma com o vendedor da região (e um supervisor).
-- Cliente novo recebe o vendedor da região mais específica (bairro > faixa de CEP > cidade); o cliente que não cai em nenhuma região
-- fica sem vendedor e aparece na fila «sem vendedor». Sem coluna nova em pessoas: o dono do cliente continua em pessoas.vendedor_id.
CREATE TABLE carteira_regioes (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  nome          text NOT NULL CHECK (length(nome) BETWEEN 1 AND 80),
  tipo          text NOT NULL CHECK (tipo IN ('cidade', 'bairro', 'cep')),
  uf            text CHECK (uf IS NULL OR uf ~ '^[A-Z]{2}$'),
  cidade        text CHECK (cidade IS NULL OR length(cidade) BETWEEN 1 AND 80),
  bairro        text CHECK (bairro IS NULL OR length(bairro) BETWEEN 1 AND 80),
  cep_inicio    text CHECK (cep_inicio IS NULL OR cep_inicio ~ '^[0-9]{8}$'),
  cep_fim       text CHECK (cep_fim IS NULL OR cep_fim ~ '^[0-9]{8}$'),
  vendedor_id   uuid NOT NULL REFERENCES funcionarios(id),
  supervisor_id uuid REFERENCES funcionarios(id),
  ordem         smallint NOT NULL DEFAULT 0,
  ativa         boolean NOT NULL DEFAULT true,
  created_by    uuid,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome),
  CHECK (tipo <> 'cidade' OR (cidade IS NOT NULL AND uf IS NOT NULL AND bairro IS NULL AND cep_inicio IS NULL AND cep_fim IS NULL)),
  CHECK (tipo <> 'bairro' OR (cidade IS NOT NULL AND uf IS NOT NULL AND bairro IS NOT NULL AND cep_inicio IS NULL AND cep_fim IS NULL)),
  CHECK (tipo <> 'cep' OR (cep_inicio IS NOT NULL AND cep_fim IS NOT NULL AND cep_inicio <= cep_fim AND cidade IS NULL AND bairro IS NULL))
);
-- as FKs compostas (tenant_id, coluna) precisam de índice sem filtro (PERF-10): apagar ou inativar o vendedor não varre a tabela
CREATE INDEX carteira_regioes_vendedor_id_fk_idx ON carteira_regioes (tenant_id, vendedor_id);
CREATE INDEX carteira_regioes_supervisor_id_fk_idx ON carteira_regioes (tenant_id, supervisor_id);

ALTER TABLE carteira_regioes ENABLE ROW LEVEL SECURITY;
ALTER TABLE carteira_regioes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON carteira_regioes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE carteira_regioes;
