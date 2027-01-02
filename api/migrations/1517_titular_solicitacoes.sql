-- CAD-02: direitos do titular (LGPD). Cada «Relatório de dados» e cada «Anonimizar» ficam registrados: quem pediu, quando o titular
-- pediu (o prazo legal é de 15 dias), o que foi feito e o resumo do que foi tocado. A tabela só recebe linhas (nada de UPDATE nem DELETE).
-- A pessoa anonimizada não é apagada: ela fica inativa, com marcadores no lugar dos dados pessoais, e as notas e valores continuam
-- apontando para ela (guarda fiscal de 5 anos, CTN art. 195 e 173).
-- +goose Up
ALTER TABLE pessoas ADD COLUMN anonimizado_em timestamptz;

CREATE TABLE titular_solicitacoes (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  tipo            text NOT NULL CHECK (tipo IN ('relatorio', 'anonimizacao')),
  papel           text NOT NULL CHECK (papel IN ('cliente', 'fornecedor', 'transportadora')),
  pessoa_id       uuid NOT NULL REFERENCES pessoas(id),
  pessoa_codigo   bigint NOT NULL,
  formato         text NOT NULL DEFAULT '' CHECK (formato IN ('', 'pdf', 'json')),
  solicitante     text NOT NULL DEFAULT '',                 -- quem pediu: o próprio titular, por qual meio (texto livre)
  solicitada_em   date NOT NULL DEFAULT current_date,       -- dia em que o titular fez o pedido
  prazo_em        date NOT NULL,                            -- solicitada_em + 15 dias
  resultado       text NOT NULL CHECK (resultado IN ('relatorio_gerado', 'anonimizado', 'recusado_bloqueado')),
  motivo          text NOT NULL DEFAULT '',                 -- por que não anonimizou (nota emitida, conta em aberto)
  resumo          jsonb NOT NULL DEFAULT '{}'::jsonb,
  por_id          uuid,
  por_nome        text NOT NULL DEFAULT '',
  canal           text NOT NULL DEFAULT '',
  atendida_em     timestamptz NOT NULL DEFAULT now(),
  CHECK (prazo_em >= solicitada_em)
);
CREATE INDEX titular_solicitacoes_pessoa_idx ON titular_solicitacoes (tenant_id, pessoa_id, atendida_em DESC);
CREATE INDEX titular_solicitacoes_lista_idx ON titular_solicitacoes (tenant_id, atendida_em DESC);
ALTER TABLE titular_solicitacoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE titular_solicitacoes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON titular_solicitacoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
REVOKE UPDATE, DELETE, TRUNCATE ON titular_solicitacoes FROM nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE titular_solicitacoes;
ALTER TABLE pessoas DROP COLUMN anonimizado_em;
