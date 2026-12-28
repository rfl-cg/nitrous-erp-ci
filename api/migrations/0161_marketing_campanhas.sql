-- +goose Up
CREATE TABLE mk_campanhas (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  nome text NOT NULL CHECK (char_length(nome) BETWEEN 1 AND 100),
  situacao text NOT NULL DEFAULT 'rascunho' CHECK (situacao IN ('rascunho','agendada','enviando','pausada','enviada','cancelada')),
  assunto text NOT NULL DEFAULT '',
  pre_cabecalho text NOT NULL DEFAULT '',
  remetente_nome text NOT NULL DEFAULT '',
  responder_para text NOT NULL DEFAULT '',
  loja_id uuid REFERENCES lojas(id),
  condicoes jsonb NOT NULL CHECK (jsonb_typeof(condicoes) = 'array'),
  combinar text NOT NULL CHECK (combinar IN ('e','ou')),
  blocos jsonb NOT NULL CHECK (jsonb_typeof(blocos) = 'array'),
  html_final text NOT NULL DEFAULT '',
  agendada_para timestamptz,
  iniciada_em timestamptz,
  concluida_em timestamptz,
  pausa_motivo text NOT NULL DEFAULT '',
  criado_por uuid REFERENCES users(id),
  criado_em timestamptz NOT NULL DEFAULT now(),
  versao integer NOT NULL DEFAULT 1
);
CREATE INDEX mk_campanhas_lista ON mk_campanhas (tenant_id, criado_em DESC, id);
ALTER TABLE mk_campanhas ENABLE ROW LEVEL SECURITY;
ALTER TABLE mk_campanhas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mk_campanhas USING (tenant_id=app_tenant()) WITH CHECK (tenant_id=app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE mk_campanhas;
