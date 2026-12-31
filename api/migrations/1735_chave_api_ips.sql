-- +goose Up
-- PERM-30 (§23.1): a chave de API ganha lista própria de IPs (CIDR ou IP solto). Vazia = qualquer IP, como sempre.
ALTER TABLE api_keys ADD COLUMN ips text[] NOT NULL DEFAULT '{}';
GRANT SELECT (ips) ON api_keys TO nitrous_sys;

-- +goose Down
ALTER TABLE api_keys DROP COLUMN ips;
