-- W-02: notificações no ERP (o sino). O consumidor «sino» do despachante de eventos (W-01) grava um aviso por usuário
-- que pode vê-lo (permissão + loja), idempotente por (usuário, evento): a entrega «pelo menos uma vez» não duplica.
-- O lido é por usuário. Os avisos ficam 90 dias (o expurgo roda junto com o dos eventos, como nitrous_sys).
-- Preferências por usuário: só as exceções ao padrão (tudo ligado) ficam gravadas.

-- +goose Up
CREATE TABLE notificacoes (
  id           uuid PRIMARY KEY,
  tenant_id    uuid NOT NULL REFERENCES tenants(id),
  user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  evento_id    uuid NOT NULL, -- sem FK de propósito: o evento sai em 30 dias e o aviso fica 90
  aviso        text NOT NULL, -- tipo de aviso (catálogo do pacote notificacoes), não o tipo do evento
  categoria    text NOT NULL CHECK (categoria IN ('fiscal', 'estoque', 'financeiro', 'compras', 'vendas', 'sistema')),
  importancia  text NOT NULL CHECK (importancia IN ('critica', 'atencao', 'info')),
  titulo       text NOT NULL,
  texto        text NOT NULL DEFAULT '',
  link         text NOT NULL DEFAULT '', -- caminho da tela do fato, dentro do app
  loja_id      uuid REFERENCES lojas(id), -- nulo: aviso da empresa toda
  ocorrida_em  timestamptz NOT NULL,
  lida_em      timestamptz,
  UNIQUE (user_id, evento_id)
);
CREATE INDEX notificacoes_usuario_idx ON notificacoes (user_id, ocorrida_em DESC);
CREATE INDEX notificacoes_nao_lidas_idx ON notificacoes (user_id) WHERE lida_em IS NULL;
CREATE INDEX notificacoes_expurgo_idx ON notificacoes (ocorrida_em);

CREATE TABLE notificacao_preferencias (
  tenant_id  uuid NOT NULL REFERENCES tenants(id),
  user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  aviso      text NOT NULL,
  sino       boolean NOT NULL,
  PRIMARY KEY (user_id, aviso)
);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['notificacoes', 'notificacao_preferencias'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

GRANT SELECT, INSERT, UPDATE, DELETE ON notificacoes, notificacao_preferencias TO nitrous_app;

-- Expurgo (nitrous_sys, entre empresas): só lê id e data (nunca o texto) e apaga os avisos com mais de 90 dias.
GRANT SELECT (id, ocorrida_em), DELETE ON notificacoes TO nitrous_sys;
CREATE POLICY sys_ler ON notificacoes FOR SELECT TO nitrous_sys USING (true);
CREATE POLICY sys_expurgar ON notificacoes FOR DELETE TO nitrous_sys USING (true);

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE notificacao_preferencias, notificacoes;
