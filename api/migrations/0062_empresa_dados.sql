-- +goose Up
ALTER TABLE fiscal_lojas ADD COLUMN tipo_pessoa text NOT NULL DEFAULT 'PJ' CHECK (tipo_pessoa IN ('PF','PJ')),
 ADD COLUMN celular text NOT NULL DEFAULT '', ADD COLUMN site text NOT NULL DEFAULT '';
CREATE TABLE loja_inscricoes_st (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 tenant_id uuid NOT NULL REFERENCES tenants(id),
 loja_id uuid NOT NULL REFERENCES lojas(id),
 uf text NOT NULL CHECK (uf IN ('AC','AL','AP','AM','BA','CE','DF','ES','GO','MA','MT','MS','MG','PA','PB','PR','PE','PI','RJ','RN','RS','RO','RR','SC','SP','SE','TO')),
 inscricao text NOT NULL CHECK (inscricao ~ '^[0-9]{2,14}$'),
 UNIQUE (loja_id, uf)
);
ALTER TABLE loja_inscricoes_st ENABLE ROW LEVEL SECURITY;
ALTER TABLE loja_inscricoes_st FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON loja_inscricoes_st USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON loja_inscricoes_st TO nitrous_app;
SELECT app_fk_tenant();

-- +goose Down
DROP TABLE loja_inscricoes_st;
ALTER TABLE fiscal_lojas DROP COLUMN tipo_pessoa, DROP COLUMN celular, DROP COLUMN site;
