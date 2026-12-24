-- +goose Up
-- UX-04: visões salvas das listas (filtros, colunas visíveis e ordem), pessoais ou compartilhadas com a equipe.
-- Uma linha por visão; o JSON de «config» é validado pelo service (formato fechado). Compartilhada = as pessoas com a
-- permissão de ver a lista leem; só a dona altera ou apaga. A visão padrão de cada pessoa fica em usuario_preferencias_ui
-- (chave «visoes_padrao»), não aqui.
CREATE TABLE visoes_lista (
  id             uuid PRIMARY KEY,
  tenant_id      uuid NOT NULL REFERENCES tenants(id),
  user_id        uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  tela           text NOT NULL CHECK (tela ~ '^[a-z][a-z_]{0,39}$'),
  nome           text NOT NULL CHECK (char_length(nome) BETWEEN 1 AND 60),
  config         jsonb NOT NULL,
  compartilhada  boolean NOT NULL DEFAULT false,
  criado_em      timestamptz NOT NULL DEFAULT now(),
  atualizado_em  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX visoes_lista_nome_uq ON visoes_lista (tenant_id, user_id, tela, lower(nome));
CREATE INDEX visoes_lista_tela_idx ON visoes_lista (tenant_id, tela);

ALTER TABLE visoes_lista ENABLE ROW LEVEL SECURITY;
ALTER TABLE visoes_lista FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON visoes_lista USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

GRANT SELECT, INSERT, UPDATE, DELETE ON visoes_lista TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE visoes_lista;
