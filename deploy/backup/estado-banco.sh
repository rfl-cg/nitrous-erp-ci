#!/usr/bin/env bash
# Retrato do banco, só leitura, para tirar ANTES e DEPOIS de trocar a imagem do Postgres (docs/PRODUCAO.md): as duas saídas só
# podem diferir na linha da imagem. Roda onde está o contêiner; da máquina de deploy:
#   ssh root@<VPS> 'bash -s' < deploy/backup/estado-banco.sh
# NITROUS_PG_CONTAINER: nome do contêiner (padrão nitrous-postgres).
set -euo pipefail
c="${NITROUS_PG_CONTAINER:-nitrous-postgres}"
docker inspect -f 'imagem: {{.Config.Image}}' "$c"
docker exec "$c" psql -v ON_ERROR_STOP=1 -U nitrous -d nitrous -At \
  -c "select version()" \
  -c "select 'archive_mode: ' || current_setting('archive_mode')" \
  -c "select 'colação de ' || datname || ': gravada ' || coalesce(datcollversion, '-') || ', atual ' || coalesce(pg_database_collation_actual_version(oid), '-') from pg_database where datallowconn order by datname" \
  -c "select 'empresas: ' || count(*) from tenants" \
  -c "select 'usuários: ' || count(*) from users" \
  -c "select 'pessoas: ' || count(*) from pessoas" \
  -c "select 'pedidos: ' || count(*) from pedidos" \
  -c "select 'migration: ' || max(version_id) from goose_db_version"
