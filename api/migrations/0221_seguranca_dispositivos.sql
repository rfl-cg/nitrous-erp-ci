-- S-09: aparelhos conhecidos de cada administrador, para avisar da entrada de um aparelho ou rede nunca vista.
-- Só um resumo (hash) da rede (/24 ou /48) e do navegador; o IP inteiro e o texto do navegador não são guardados.
-- Some depois de 90 dias sem uso (LGPD) e o usuário apagado leva os seus junto.

-- +goose Up
CREATE TABLE seguranca_dispositivos (
  id           uuid PRIMARY KEY,
  tenant_id    uuid NOT NULL REFERENCES tenants(id),
  user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  impressao    text NOT NULL, -- sha256 de usuário + rede + navegador
  rede         text NOT NULL DEFAULT '', -- mascarada, só para mostrar («203.0.*.*»)
  navegador    text NOT NULL DEFAULT '',
  primeiro_em  timestamptz NOT NULL DEFAULT now(),
  ultimo_em    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (user_id, impressao)
);
CREATE INDEX seguranca_dispositivos_expurgo_idx ON seguranca_dispositivos (ultimo_em);

-- +goose StatementBegin
DO $$
BEGIN
  ALTER TABLE seguranca_dispositivos ENABLE ROW LEVEL SECURITY;
  CREATE POLICY tenant_isolation ON seguranca_dispositivos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
END $$;
-- +goose StatementEnd

GRANT SELECT, INSERT, UPDATE, DELETE ON seguranca_dispositivos TO nitrous_app;

GRANT SELECT (id, ultimo_em), DELETE ON seguranca_dispositivos TO nitrous_sys;
CREATE POLICY sys_ler ON seguranca_dispositivos FOR SELECT TO nitrous_sys USING (true);
CREATE POLICY sys_expurgar ON seguranca_dispositivos FOR DELETE TO nitrous_sys USING (true);

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE seguranca_dispositivos;
