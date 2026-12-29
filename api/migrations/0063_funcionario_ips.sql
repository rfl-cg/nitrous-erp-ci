-- +goose Up
ALTER TABLE funcionarios ADD COLUMN ips text[] NOT NULL DEFAULT '{}';
GRANT SELECT (ips) ON funcionarios TO nitrous_sys;
-- +goose Down
ALTER TABLE funcionarios DROP COLUMN ips;
