-- Papel usado pela API em tempo de execução: sem superusuário e sem BYPASSRLS,
-- para que as policies de Row-Level Security sempre se apliquem.
-- O papel nitrous_sys (login, OAuth e links públicos; também sem superusuário e sem BYPASSRLS) é criado pela migration 0038,
-- e a API define a senha dele na subida (NITROUS_DATABASE_SYS_URL = nitrous_sys:nitrous_sys em dev).
CREATE ROLE nitrous_app LOGIN PASSWORD 'nitrous_app' NOSUPERUSER NOBYPASSRLS;
CREATE DATABASE nitrous_test OWNER nitrous;
GRANT CONNECT ON DATABASE nitrous TO nitrous_app;
GRANT CONNECT ON DATABASE nitrous_test TO nitrous_app;
-- Criado já aqui porque papéis não vão no pg_dump: um backup restaurado num Postgres novo precisa dele antes.
CREATE ROLE nitrous_sys NOLOGIN NOSUPERUSER NOBYPASSRLS;
