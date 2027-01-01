-- GER-01: «quem liberou». Cada vez que um código de gerente libera desconto, regra do vendedor (REG-01) ou, no futuro,
-- uma alçada (ALC-02), a linha guarda qual gerente liberou e o que foi liberado. Só acrescenta: sem UPDATE e sem DELETE
-- (regra 9). Pedido gravado antes desta migration não ganha linha (regra 11).

-- +goose Up
CREATE TABLE pedido_liberacoes (
  id           uuid PRIMARY KEY,
  tenant_id    uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  pedido_id    uuid NOT NULL REFERENCES pedidos(id),
  regra        text NOT NULL CHECK (regra IN ('desconto', 'preco_travado', 'parcelas', 'pedido_minimo', 'forma', 'tabela', 'abaixo_custo', 'alcada', 'limite_credito')),
  liberado_por uuid NOT NULL REFERENCES funcionarios(id),
  valor_ref    text NOT NULL DEFAULT '',
  criada_em    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX pedido_liberacoes_pedido ON pedido_liberacoes (pedido_id, criada_em);

ALTER TABLE pedido_liberacoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE pedido_liberacoes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pedido_liberacoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

GRANT SELECT, INSERT ON pedido_liberacoes TO nitrous_app;
REVOKE UPDATE, DELETE ON pedido_liberacoes FROM nitrous_app; -- a trilha só acrescenta

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE pedido_liberacoes;
