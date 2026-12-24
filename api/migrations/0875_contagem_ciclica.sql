-- EST-01: contagem cíclica. Em vez de parar a loja para o balanço, o sistema sugere a cada semana uma contagem pequena (itens da
-- Curva ABC na frequência da classe, mais os que divergiram na última contagem e os de saldo negativo). Desligada por padrão: sem a
-- linha de configuração ou com ligado = false, nada muda para a loja. A sugestão é calculada na hora (não se guarda); só a contagem
-- aceita vira linha em `contagens` (o fluxo de LX-08) e os itens da rodada ficam em `contagem_sugeridos`.
-- +goose Up
CREATE TABLE contagem_ciclica_config (
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id          uuid NOT NULL REFERENCES lojas(id),
  ligado           boolean NOT NULL DEFAULT false,
  freq_a_dias      int NOT NULL DEFAULT 30  CHECK (freq_a_dias BETWEEN 1 AND 730),
  freq_b_dias      int NOT NULL DEFAULT 90  CHECK (freq_b_dias BETWEEN 1 AND 730),
  freq_c_dias      int NOT NULL DEFAULT 180 CHECK (freq_c_dias BETWEEN 1 AND 730),
  divergencia_dias int NOT NULL DEFAULT 14  CHECK (divergencia_dias BETWEEN 1 AND 730),
  tamanho_rodada   int NOT NULL DEFAULT 30  CHECK (tamanho_rodada BETWEEN 1 AND 200),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (loja_id)
);
ALTER TABLE contagem_ciclica_config ENABLE ROW LEVEL SECURITY;
ALTER TABLE contagem_ciclica_config FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON contagem_ciclica_config USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- Os produtos que a gerência aceitou contar na rodada, com a classe e o motivo da sugestão. Só a lista: o ajuste continua sendo
-- o da contagem (contagem_itens, estoque/movimento.Aplicar ao fechar).
CREATE TABLE contagem_sugeridos (
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  contagem_id uuid NOT NULL REFERENCES contagens(id),
  item_id     uuid NOT NULL REFERENCES itens(id),
  classe      text NOT NULL DEFAULT 'C' CHECK (classe IN ('A', 'B', 'C')),
  motivo      text NOT NULL CHECK (motivo IN ('saldo_negativo', 'divergencia', 'curva')),
  PRIMARY KEY (contagem_id, item_id)
);
ALTER TABLE contagem_sugeridos ENABLE ROW LEVEL SECURITY;
ALTER TABLE contagem_sugeridos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON contagem_sugeridos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE contagem_sugeridos;
DROP TABLE contagem_ciclica_config;
