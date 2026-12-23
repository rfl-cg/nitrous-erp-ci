-- CAD-01: mesclar cadastros duplicados (cliente, fornecedor e transportadora). Cada mesclagem fica registrada: quem ficou (destino),
-- quem foi absorvido (origem), quem mesclou, quando e o resumo do que foi religado. O cadastro absorvido não é apagado: fica inativo
-- e a ficha dele mostra «mesclado em …». Não há desfazer. A tabela só recebe linhas (nada de UPDATE nem DELETE).
-- +goose Up
CREATE TABLE cadastro_mesclagens (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  papel       text NOT NULL CHECK (papel IN ('cliente', 'fornecedor', 'transportadora')),
  origem_id   uuid NOT NULL REFERENCES pessoas(id),       -- o cadastro absorvido
  destino_id  uuid NOT NULL REFERENCES pessoas(id),       -- o cadastro que ficou
  por_id      uuid,                                       -- quem mesclou (usuário ou chave de API)
  por_nome    text NOT NULL DEFAULT '',
  canal       text NOT NULL DEFAULT '',
  resumo      jsonb NOT NULL DEFAULT '{}'::jsonb,         -- tabelas religadas, contatos e endereços juntados, consentimento final
  mesclado_em timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, origem_id),                          -- um cadastro só é absorvido uma vez
  CHECK (origem_id <> destino_id)
);
CREATE INDEX cadastro_mesclagens_destino_idx ON cadastro_mesclagens (tenant_id, destino_id, mesclado_em DESC);
ALTER TABLE cadastro_mesclagens ENABLE ROW LEVEL SECURITY;
ALTER TABLE cadastro_mesclagens FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON cadastro_mesclagens USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
REVOKE UPDATE, DELETE, TRUNCATE ON cadastro_mesclagens FROM nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE cadastro_mesclagens;
