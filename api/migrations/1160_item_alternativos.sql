-- +goose Up
-- ALT-01: item alternativo (substituto sugerido). O item A lista outros itens que podem ser vendidos no lugar dele quando falta
-- saldo; `bidirecional` faz o vínculo valer também de B para A. A venda só sugere: nada troca sozinho nem bloqueia. A sugestão é
-- de um nível só (o alternativo do alternativo não entra), então não há ciclo.
CREATE TABLE item_alternativos (
  id             uuid PRIMARY KEY,
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  item_id        uuid NOT NULL REFERENCES itens(id) ON DELETE CASCADE,
  alternativo_id uuid NOT NULL REFERENCES itens(id) ON DELETE CASCADE,
  bidirecional   boolean NOT NULL DEFAULT false,
  observacao     text NOT NULL DEFAULT '' CHECK (length(observacao) <= 200),
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  CHECK (item_id <> alternativo_id)
);
CREATE UNIQUE INDEX item_alternativos_par_uq ON item_alternativos (tenant_id, item_id, alternativo_id);
CREATE INDEX item_alternativos_alt_idx ON item_alternativos (tenant_id, alternativo_id);
ALTER TABLE item_alternativos ENABLE ROW LEVEL SECURITY;
ALTER TABLE item_alternativos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON item_alternativos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON item_alternativos TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE item_alternativos;
