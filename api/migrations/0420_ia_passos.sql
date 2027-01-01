-- +goose Up
-- CO-02: a Conversa que opera o ERP nos outros módulos (compras, financeiro, estoque, agenda). Cada ação confirmada por uma pessoa
-- (ia_acoes, IA-01) vira um «passo» da conversa; o passo guarda como desfazer aquilo pelo mesmo service do módulo. A tabela não tem
-- regra de negócio: só liga a ação confirmada ao registro criado e ao jeito de desfazer.
CREATE TABLE ia_passos (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  usuario_id  uuid NOT NULL REFERENCES users(id),
  acao_id     uuid NOT NULL REFERENCES ia_acoes(id),
  modulo      text NOT NULL CHECK (modulo IN ('financeiro', 'estoque', 'compras', 'agenda')),
  ferramenta  text NOT NULL,
  titulo      text NOT NULL,
  registro_id uuid,
  link        text NOT NULL DEFAULT '',
  reverso     jsonb NOT NULL DEFAULT '{}',
  estado      text NOT NULL DEFAULT 'ativo' CHECK (estado IN ('ativo', 'desfeito')),
  created_at  timestamptz NOT NULL DEFAULT now(),
  desfeito_em timestamptz
);
-- uma ação confirmada vira um passo só (confirmar duas vezes não duplica)
CREATE UNIQUE INDEX ia_passos_acao ON ia_passos (tenant_id, acao_id);
CREATE INDEX ia_passos_usuario ON ia_passos (tenant_id, usuario_id, estado, created_at DESC);
ALTER TABLE ia_passos ENABLE ROW LEVEL SECURITY;
ALTER TABLE ia_passos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON ia_passos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE ia_passos;
