-- OE-01: fechamento de período. O dono define, por área (vendas, compras, financeiro, estoque), uma data: até ela,
-- ninguém cria, altera, estorna ou exclui documentos. Sem linha = sem bloqueio (o comportamento de sempre).
-- Quem tem a permissão config.fechamento.excecao abre uma exceção por tempo curto, e cada uso fica no histórico (audit_log).

-- +goose Up
CREATE TABLE periodo_bloqueios (
  tenant_id      uuid NOT NULL REFERENCES tenants(id),
  area           text NOT NULL CHECK (area IN ('vendas', 'compras', 'financeiro', 'estoque')),
  bloqueado_ate  date NOT NULL,
  por_id         uuid,
  por_nome       text NOT NULL DEFAULT '',
  atualizado_em  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, area)
);

CREATE TABLE periodo_excecoes (
  id              uuid PRIMARY KEY,
  tenant_id       uuid NOT NULL REFERENCES tenants(id),
  area            text NOT NULL CHECK (area IN ('vendas', 'compras', 'financeiro', 'estoque')),
  usuario_id      uuid NOT NULL REFERENCES users(id),
  ate             timestamptz NOT NULL,
  motivo          text NOT NULL CHECK (length(btrim(motivo)) > 0),
  criada_por_id   uuid,
  criada_por_nome text NOT NULL DEFAULT '',
  created_at      timestamptz NOT NULL DEFAULT now(),
  revogada_em     timestamptz
);
CREATE INDEX periodo_excecoes_uso_idx ON periodo_excecoes (tenant_id, area, usuario_id, ate DESC) WHERE revogada_em IS NULL;

ALTER TABLE periodo_bloqueios ENABLE ROW LEVEL SECURITY;
ALTER TABLE periodo_excecoes ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON periodo_bloqueios USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
CREATE POLICY tenant_isolation ON periodo_excecoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON periodo_bloqueios, periodo_excecoes TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE periodo_excecoes, periodo_bloqueios;
