#!/usr/bin/env bash
# DB-01: mede tamanho e linhas de cada tabela (com e sem tenant_id) para achar as que só crescem.
# Uso: bash scripts/retencao-medir.sh [banco] (padrão: nitrous). Usa o Postgres do compose de dev.
set -euo pipefail
BANCO="${1:-nitrous}"
docker exec -i nitrous-dev-postgres-1 psql -U nitrous -d "$BANCO" -A -F $'\t' -P footer=off <<'SQL'
SELECT c.relname AS tabela,
       c.reltuples::bigint AS linhas_estimadas,
       pg_size_pretty(pg_total_relation_size(c.oid)) AS tamanho,
       EXISTS (SELECT 1 FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attname = 'tenant_id' AND NOT a.attisdropped) AS tem_tenant_id,
       (SELECT string_agg(a.attname, ',') FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
          AND a.attname ~ '(created_at|criado_em|ocorri|expira|vence|valid_until|used_at|revoked)') AS colunas_de_data
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = 'public' AND c.relkind = 'r' AND c.relname <> 'goose_db_version'
ORDER BY pg_total_relation_size(c.oid) DESC;
SQL
