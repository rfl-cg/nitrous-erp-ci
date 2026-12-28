-- CT-09 (fase 2): pendências entre o contador e a empresa (pedido, conversa e baixa), com a marca «impede o SPED e o fechamento».
-- +goose Up
CREATE TABLE contab_pendencias (
  id               uuid PRIMARY KEY,
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  competencia      date NOT NULL,
  tipo             text NOT NULL CHECK (tipo IN ('nota', 'lancamento', 'cadastro', 'documento', 'outro')),
  referencia       text NOT NULL DEFAULT '' CHECK (length(referencia) <= 120),
  titulo           text NOT NULL CHECK (length(titulo) BETWEEN 3 AND 120),
  bloqueia         boolean NOT NULL DEFAULT false,
  status           text NOT NULL DEFAULT 'aberta' CHECK (status IN ('aberta', 'respondida', 'resolvida')),
  criada_por_tipo  text NOT NULL CHECK (criada_por_tipo IN ('contador', 'empresa')),
  criada_por_nome  text NOT NULL DEFAULT '',
  resolvida_em     timestamptz,
  resolvida_por    text NOT NULL DEFAULT '',
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX contab_pendencias_idx ON contab_pendencias (tenant_id, competencia, status);
ALTER TABLE contab_pendencias ENABLE ROW LEVEL SECURITY;
ALTER TABLE contab_pendencias FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON contab_pendencias USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

CREATE TABLE contab_pendencia_msgs (
  id           uuid PRIMARY KEY,
  tenant_id    uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  pendencia_id uuid NOT NULL REFERENCES contab_pendencias(id) ON DELETE CASCADE,
  autor_tipo   text NOT NULL CHECK (autor_tipo IN ('contador', 'empresa')),
  autor_nome   text NOT NULL DEFAULT '',
  texto        text NOT NULL CHECK (length(texto) BETWEEN 1 AND 2000),
  created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX contab_pendencia_msgs_idx ON contab_pendencia_msgs (tenant_id, pendencia_id, created_at);
ALTER TABLE contab_pendencia_msgs ENABLE ROW LEVEL SECURITY;
ALTER TABLE contab_pendencia_msgs FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON contab_pendencia_msgs USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE contab_pendencia_msgs;
DROP TABLE contab_pendencias;
