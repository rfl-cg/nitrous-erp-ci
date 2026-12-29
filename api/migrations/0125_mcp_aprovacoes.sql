-- P-01b: pedidos de escrita feitos por agentes (MCP) que esperam uma pessoa. Guarda a operação exata (ferramenta e
-- argumentos), quem pediu (a chave de API ou o acesso OAuth e a pessoa por trás), o que mudaria (resumo e detalhes, para a
-- tela) e o desfecho. O pedido executa no máximo uma vez: 'pendente' vira 'executando' numa só instrução (quem ganha executa).

-- +goose Up
CREATE TABLE mcp_aprovacoes (
  id                      uuid PRIMARY KEY,
  tenant_id               uuid NOT NULL REFERENCES tenants(id),
  loja_id                 uuid NOT NULL REFERENCES lojas(id),
  numero                  bigint GENERATED ALWAYS AS IDENTITY,
  ferramenta              text NOT NULL,
  classe                  text NOT NULL,
  risco                   text NOT NULL CHECK (risco IN ('baixo', 'medio', 'alto')),
  titulo                  text NOT NULL,
  resumo                  text NOT NULL DEFAULT '',
  argumentos              jsonb NOT NULL,
  detalhes                jsonb NOT NULL DEFAULT '[]', -- linhas «campo, antes, depois» para a tela
  justificativa           text,                        -- texto do agente (não confiável)
  cliente_nome            text NOT NULL DEFAULT '',    -- o agente: «Chave de API: ...» ou «Pessoa (app OAuth)»
  solicitante_tipo        text NOT NULL CHECK (solicitante_tipo IN ('chave_api', 'oauth')),
  solicitante_id          uuid,                        -- a chave de API, ou o usuário do OAuth
  solicitante_usuario_id  uuid,                        -- a pessoa por trás: é com ela que «quem pediu não aprova» pode comparar
  solicitante_nome        text NOT NULL DEFAULT '',
  hash_pedido             text NOT NULL,               -- ferramenta + argumentos + agente: o mesmo pedido repetido devolve o pendente
  solicitada_em           timestamptz NOT NULL DEFAULT now(),
  expira_em               timestamptz NOT NULL,
  estado                  text NOT NULL DEFAULT 'pendente' CHECK (estado IN ('pendente', 'executando', 'aprovada', 'falhou', 'rejeitada', 'expirada')),
  decisor_id              uuid,
  decisor_nome            text,
  decisao_motivo          text,
  decidida_em             timestamptz,
  executada_em            timestamptz,
  resultado               jsonb,
  erro_execucao           text,
  CHECK (estado <> 'rejeitada' OR length(btrim(coalesce(decisao_motivo, ''))) > 0)
);
CREATE UNIQUE INDEX mcp_aprovacoes_pendente_uq ON mcp_aprovacoes (tenant_id, hash_pedido) WHERE estado = 'pendente';
CREATE INDEX mcp_aprovacoes_lista_idx ON mcp_aprovacoes (tenant_id, estado, solicitada_em DESC);
CREATE INDEX mcp_aprovacoes_agente_idx ON mcp_aprovacoes (tenant_id, solicitante_id, solicitada_em DESC);

-- +goose StatementBegin
DO $$
BEGIN
  ALTER TABLE mcp_aprovacoes ENABLE ROW LEVEL SECURITY;
  CREATE POLICY tenant_isolation ON mcp_aprovacoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
END $$;
-- +goose StatementEnd

GRANT SELECT, INSERT, UPDATE, DELETE ON mcp_aprovacoes TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE mcp_aprovacoes;
