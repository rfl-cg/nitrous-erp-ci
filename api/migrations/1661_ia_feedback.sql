-- IA-V2-08: joinha / polegar para baixo por resposta do Assistente. Um voto por pessoa e por mensagem (mudar o voto troca a linha); o motivo é opcional.
-- Só a pessoa dona da conversa vota na resposta dela; a empresa vê o total e o resumo por ferramenta (sem o texto das conversas).
-- +goose Up
CREATE TABLE ia_feedback (
  id            uuid PRIMARY KEY,
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  mensagem_id   uuid NOT NULL REFERENCES ia_mensagens(id) ON DELETE CASCADE,
  usuario_id    uuid NOT NULL REFERENCES users(id),
  voto          smallint NOT NULL CHECK (voto IN (1, -1)),
  motivo        text NOT NULL DEFAULT '' CHECK (length(motivo) <= 300),
  created_at    timestamptz NOT NULL DEFAULT now(),
  atualizado_em timestamptz NOT NULL DEFAULT now(),
  UNIQUE (mensagem_id, usuario_id)
);
CREATE INDEX ia_feedback_dia ON ia_feedback (tenant_id, atualizado_em DESC);
CREATE INDEX ia_feedback_usuario ON ia_feedback (tenant_id, usuario_id);
ALTER TABLE ia_feedback ENABLE ROW LEVEL SECURITY;
ALTER TABLE ia_feedback FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON ia_feedback USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON ia_feedback TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE ia_feedback;
