-- LX-12: comunicados do escritório para a equipe. Quem tem «comunicados.publicar» escreve título e texto (anexo opcional na tabela
-- `anexos`, entidade «comunicado»), escolhe o público (todos, lojas, grupos de acesso ou pessoas) e pode exigir confirmação de leitura.
-- Na publicação o público vira uma lista de destinatários (uma linha por pessoa): é dela que saem o sino, o card de destaque e o
-- relatório de quem leu e confirmou. Entrar na loja ou no grupo depois não faz a pessoa receber um comunicado antigo.

-- +goose Up
CREATE TABLE comunicados (
  id                uuid PRIMARY KEY,
  tenant_id         uuid NOT NULL REFERENCES tenants(id),
  titulo            text NOT NULL CHECK (length(titulo) BETWEEN 1 AND 200),
  texto             text NOT NULL CHECK (length(texto) BETWEEN 1 AND 5000),
  exige_confirmacao boolean NOT NULL DEFAULT false,
  publico           text NOT NULL CHECK (publico IN ('todos', 'lojas', 'grupos', 'pessoas')),
  alvo_ids          uuid[] NOT NULL DEFAULT '{}', -- ids de lojas, grupos ou usuários, conforme o público (o service confere que são da empresa)
  criado_por        uuid NOT NULL REFERENCES users(id),
  publicado_em      timestamptz NOT NULL DEFAULT now(),
  arquivado_em      timestamptz,
  arquivado_por     uuid REFERENCES users(id)
);
CREATE INDEX comunicados_lista_idx ON comunicados (tenant_id, publicado_em DESC);
-- Índices das FKs compostas (tenant_id, criado_por) e (tenant_id, arquivado_por): sem filtro ou só IS NOT NULL (TestArquiteturaFKCompostaTemIndice).
CREATE INDEX comunicados_criado_por_idx ON comunicados (criado_por);
CREATE INDEX comunicados_arquivado_por_idx ON comunicados (arquivado_por) WHERE arquivado_por IS NOT NULL;

CREATE TABLE comunicado_destinatarios (
  tenant_id      uuid NOT NULL REFERENCES tenants(id),
  comunicado_id  uuid NOT NULL REFERENCES comunicados(id) ON DELETE CASCADE,
  user_id        uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  lido_em        timestamptz,
  confirmado_em  timestamptz,
  PRIMARY KEY (comunicado_id, user_id)
);
CREATE INDEX comunicado_destinatarios_usuario_idx ON comunicado_destinatarios (user_id, comunicado_id);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['comunicados', 'comunicado_destinatarios'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

GRANT SELECT, INSERT, UPDATE, DELETE ON comunicados, comunicado_destinatarios TO nitrous_app;

-- O aviso do comunicado no sino tem a própria categoria (filtro e cor).
ALTER TABLE notificacoes DROP CONSTRAINT notificacoes_categoria_check;
ALTER TABLE notificacoes ADD CONSTRAINT notificacoes_categoria_check CHECK (categoria IN ('fiscal', 'estoque', 'financeiro', 'compras', 'vendas', 'sistema', 'agenda', 'comunicados'));

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE notificacoes DROP CONSTRAINT notificacoes_categoria_check;
DELETE FROM notificacoes WHERE categoria = 'comunicados';
ALTER TABLE notificacoes ADD CONSTRAINT notificacoes_categoria_check CHECK (categoria IN ('fiscal', 'estoque', 'financeiro', 'compras', 'vendas', 'sistema', 'agenda'));
DROP TABLE comunicado_destinatarios, comunicados;
