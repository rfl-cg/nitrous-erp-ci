#!/bin/bash
# Roda uma única vez, quando o diretório de dados está vazio (entrypoint do postgres).
# Cria o papel usado pela API em tempo de execução, com o RLS sempre valendo.
# O papel nitrous_sys (login, OAuth e links públicos; sem superusuário e sem BYPASSRLS) NÃO nasce aqui: a migration 0038 o cria e a API
# liga o login e a senha dele na subida (NITROUS_DATABASE_SYS_URL), então serve para instalação nova e para as que já existem.
# A senha vem de NITROUS_APP_DB_PASSWORD (a mesma usada em NITROUS_DATABASE_URL); o psql cuida das aspas.
set -euo pipefail
: "${NITROUS_APP_DB_PASSWORD:?defina NITROUS_APP_DB_PASSWORD no ambiente do acessório postgres}"
psql -v ON_ERROR_STOP=1 -v senha="$NITROUS_APP_DB_PASSWORD" --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" <<'SQL'
CREATE ROLE nitrous_app LOGIN PASSWORD :'senha' NOSUPERUSER NOBYPASSRLS;
GRANT CONNECT ON DATABASE nitrous TO nitrous_app;
-- Também aqui (e não só na migration 0038): papéis não vão no pg_dump, e restaurar um backup num Postgres novo
-- precisa do papel antes, senão as policies sys_* e os grants dele se perdem. A migration e a API completam o resto.
CREATE ROLE nitrous_sys NOLOGIN NOSUPERUSER NOBYPASSRLS;
SQL
