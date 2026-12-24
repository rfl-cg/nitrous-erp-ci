-- +goose Up
-- Empresas criadas depois da 0046 (e antes do cadastro gravar a linha) não têm tenant_config; cria a que faltar.
INSERT INTO tenant_config(tenant_id) SELECT t.id FROM tenants t WHERE NOT EXISTS (SELECT 1 FROM tenant_config c WHERE c.tenant_id = t.id);

-- +goose Down
-- Nada a desfazer: a linha é só a configuração padrão de cada empresa.
