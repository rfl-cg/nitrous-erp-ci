#!/usr/bin/env bash
# Ensaio da TROCA DA IMAGEM do Postgres, sem tocar produção (docs/PRODUCAO.md, «Trocar a imagem do Postgres»). Prova que a imagem
# nova abre o volume criado pela ANTIGA, com o comando de produção (config/deploy.yml), e que se pode voltar:
#   1. imagem antiga: volume novo, papéis, migrations pela API, empresa e cadastros, texto acentuado indexado, um segundo banco;
#   2. a imagem nova no MESMO volume (o que o `kamal accessory reboot postgres` faz): log sem erro, mesma contagem em todas as
#      tabelas, mesma ordenação, versão de colação igual à do sistema, amcheck nos índices, login e RLS de cada papel, pg_dump e
#      pg_restore (também num cluster novo) e a API respondendo com os mesmos dados;
#   3. volta para a imagem antiga no mesmo volume;
#   4. WAL-G contra um S3 local: a imagem nova continua o prefixo da antiga e restaura o backup dela, e a antiga restaura o backup
#      da nova; depois o teste completo de restauração (testar-restauracao-local.sh) na imagem nova;
#   5. Trivy na imagem nova (scripts/seguranca.sh imagem).
#
#   deploy/backup/testar-atualizacao-banco.sh [--image NOVA] [--antiga ANTIGA] [--api IMAGEM_API] [--sem-scan]
#   IMAGEM_NOVA=<etiqueta> deploy/backup/testar-atualizacao-banco.sh      ensaia uma imagem já construída (a que vai ser publicada)
# Sem --image nem IMAGEM_NOVA constrói deploy/postgres; sem --api constrói api/Dockerfile. Sem --antiga reconstrói a imagem que estava no ar em
# 24/12/2026 (ghcr.io/rfl-cg/nitrous-postgres:17-walg3.0.9, privada): a receita dela sobre a mesma base postgres:17-trixie.
# Na próxima atualização, passe --antiga com a etiqueta que estiver no ar. Exige Docker, curl, jq e openssl.
set -euo pipefail
cd "$(dirname "$0")/../.."
export MSYS_NO_PATHCONV=1
. deploy/backup/comum-ensaio.sh

nova="${IMAGEM_NOVA:-}" antiga="" api="" scan=1
while [ $# -gt 0 ]; do
  case "$1" in
    --image) nova="$2"; shift 2 ;;
    --antiga) antiga="$2"; shift 2 ;;
    --api) api="$2"; shift 2 ;;
    --sem-scan) scan=0; shift ;;
    *) echo "argumento desconhecido: $1" >&2; exit 2 ;;
  esac
done

id="nitrous-up-$$"
rede="$id-net"
tmp="$(mktemp -d)"
limpar() {
  docker rm -fv "$id-pg" "$id-api" "$id-s3" "$id-dr" >/dev/null 2>&1 || true
  docker volume rm -f $(docker volume ls -q --filter "name=$id-") >/dev/null 2>&1 || true
  docker network rm "$rede" >/dev/null 2>&1 || true
  rm -rf "$tmp"
}
trap limpar EXIT
falha() {
  echo "FALHOU: $*" >&2
  docker logs --tail 60 "$id-pg" >&2 2>/dev/null || true
  docker logs --tail 40 "$id-api" >&2 2>/dev/null || true
  exit 1
}
igual() { [ "$1" = "$2" ] || { diff <(printf '%s\n' "$1") <(printf '%s\n' "$2") >&2 || true; falha "$3"; }; }

[ -z "$nova" ] || docker image inspect "$nova" >/dev/null 2>&1 || docker pull -q "$nova" >/dev/null
[ -n "$nova" ] || { nova="nitrous-postgres:ensaio-nova"; echo "== construindo a imagem nova =="; docker build -q -t "$nova" deploy/postgres >/dev/null; }
if [ -z "$antiga" ]; then
  antiga="nitrous-postgres:ensaio-antiga"
  echo "== reconstruindo a imagem antiga (17 + WAL-G 3.0.9) =="
  docker build -q -t "$antiga" -f - deploy/postgres >/dev/null <<'DOCKERFILE'
FROM postgres@sha256:e711be2c7ff64c9eb8883fc87571621be6caa2f943d825a49e5d20ac5b0221d7
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl jq \
 && curl -fsSL -o /tmp/walg.tar.gz https://github.com/wal-g/wal-g/releases/download/v3.0.9/wal-g-pg-24.04-amd64.tar.gz \
 && echo "444ce216230c254edef803e098a59a1746806da3e0d55671d7b0f0082db14ef4  /tmp/walg.tar.gz" | sha256sum -c - \
 && tar -xzf /tmp/walg.tar.gz -C /tmp \
 && install -m 0755 /tmp/wal-g-pg-24.04-amd64 /usr/local/bin/wal-g \
 && rm -f /tmp/walg.tar.gz /tmp/wal-g-pg-24.04-amd64 \
 && apt-get purge -y --auto-remove curl \
 && rm -rf /var/lib/apt/lists/*
COPY init/01-roles.sh /docker-entrypoint-initdb.d/01-roles.sh
COPY bin/ /usr/local/bin/
RUN chmod 0755 /docker-entrypoint-initdb.d/01-roles.sh /usr/local/bin/nitrous-*
ENV WALG_LIBSODIUM_KEY_TRANSFORM=base64
CMD ["postgres", "-c", "wal_level=replica", "-c", "archive_mode=on", "-c", "archive_command=nitrous-wal-push %p", "-c", "archive_timeout=60", "-c", "timezone=America/Sao_Paulo", "-c", "log_timezone=America/Sao_Paulo", "-c", "log_min_duration_statement=1000"]
DOCKERFILE
fi
[ -n "$api" ] || { api="nitrous-api:ensaio-banco"; echo "== construindo a API =="; docker build -q -t "$api" api >/dev/null; }

# Comando do acessório em produção. Sem a linha `cmd:` (quando o R2 existir) vale o CMD da imagem.
linha="${NITROUS_PG_CMD:-}"
if [ -z "$linha" ] && [ -f config/deploy.yml ]; then
  linha="$(awk '/^  postgres:$/{p=1;next} p&&/^  [a-z]/{p=0} p&&sub(/^    cmd: /,""){print;exit}' config/deploy.yml)"
fi
read -r -a comando <<<"$linha"
echo "comando de produção: ${linha:-(o CMD da imagem)}"

docker network create "$rede" >/dev/null
vol="$id-vol"; docker volume create "$vol" >/dev/null
ambiente=(-e POSTGRES_USER=nitrous -e POSTGRES_DB=nitrous -e PGUSER=nitrous -e PGDATABASE=nitrous -e POSTGRES_PASSWORD=pw-dono
          -e NITROUS_APP_DB_PASSWORD=pw-app)
espera_banco() {   # o servidor temporário do initdb só escuta no socket: esperar pelo TCP evita a corrida
  for _ in $(seq 1 90); do
    docker exec "$1" pg_isready -q -h 127.0.0.1 && return 0
    sleep 1
  done
  falha "o Postgres de $1 não aceitou conexões"
}
sobe() {   # $1 = imagem
  docker run -d --name "$id-pg" --network "$rede" --network-alias nitrous-postgres --shm-size=256m "${ambiente[@]}" \
    -v "$vol:/var/lib/postgresql/data" "$1" "${comando[@]}" >/dev/null
  espera_banco "$id-pg"
}
para() { docker stop -t 60 "$id-pg" >/dev/null; docker rm -v "$id-pg" >/dev/null; }
sql() { docker exec -u postgres "$id-pg" psql -v ON_ERROR_STOP=1 -qAt -d "${2:-nitrous}" -c "$1"; }
# Login por senha pela rede, como a API faz (dentro do contêiner o pg_hba confia e não provaria nada).
como() { docker run --rm --network "$rede" -e PGPASSWORD="$2" --entrypoint psql "$nova" -v ON_ERROR_STOP=1 -qAt -h nitrous-postgres -U "$1" -d "${4:-nitrous}" -c "$3"; }

sobe_api() {
  docker run -d --name "$id-api" --network "$rede" -p 127.0.0.1::8080 -e NITROUS_ENV=dev \
    -e "NITROUS_JWT_SECRET=$(openssl rand -hex 32)" \
    -e "NITROUS_DATABASE_URL=postgres://nitrous_app:pw-app@nitrous-postgres:5432/nitrous?sslmode=disable" \
    -e "NITROUS_DATABASE_ADMIN_URL=postgres://nitrous:pw-dono@nitrous-postgres:5432/nitrous?sslmode=disable" \
    -e "NITROUS_DATABASE_SYS_URL=postgres://nitrous_sys:pw-sys@nitrous-postgres:5432/nitrous?sslmode=disable" \
    "$api" >/dev/null
  url="http://$(docker port "$id-api" 8080/tcp | head -1)"
  for _ in $(seq 1 180); do
    curl -fsS "$url/readyz" >/dev/null 2>&1 && return 0
    [ "$(docker inspect -f '{{.State.Running}}' "$id-api")" = true ] || falha "a API parou na subida"
    sleep 1
  done
  falha "a API não ficou pronta"
}
para_api() { docker stop -t 30 "$id-api" >/dev/null; docker rm -v "$id-api" >/dev/null; }
chama() {   # metodo caminho [corpo] [token]
  local args=(-sS --fail-with-body -X "$1" "$url/v1$2" -H 'Content-Type: application/json')
  [ -z "${3:-}" ] || args+=(-d "$3")
  [ -z "${4:-}" ] || args+=(-H "Authorization: Bearer $4")
  local saida
  saida="$(curl "${args[@]}")" || { echo "$saida" >&2; falha "$1 $2"; }
  printf '%s\n' "$saida"
}
entra() { chama POST /auth/login '{"email":"banco@nitrous.test","senha":"senha-do-ensaio-123"}' | jq -r .access_token; }
cadastros() { { chama GET /clientes "" "$1" | jq -S '[.items[] | {id, nome}]'; chama GET /produtos "" "$1" | jq -S '[.items[] | {id, nome}]'; }; }

contagens() { docker exec -u postgres "${2:-$id-pg}" psql -v ON_ERROR_STOP=1 -qAt -d "${1:-nitrous}" -c "$SQL_CONTAGENS"; }
estado() { NITROUS_PG_CONTAINER="$id-pg" bash deploy/backup/estado-banco.sh | tail -n +2; }   # sem a linha da imagem
# Como em produção: CHECKPOINT e a parada do Kamal (`docker stop` com os 10 s padrão).
para_como_producao() { sql "checkpoint"; docker stop "$id-pg" >/dev/null; docker rm -v "$id-pg" >/dev/null; }
ordem() { sql "set enable_seqscan = off; select string_agg(t, '|' order by t) from ensaio_ordem where t > ''"; }
colacoes() {   # versão de colação gravada x a do sistema, nos bancos e em cada banco, nas colações
  sql "select datname || ' ' || coalesce(datcollversion, '-') || ' ' || coalesce(pg_database_collation_actual_version(oid), '-') || ' ' || datcollate || ' ' || datlocprovider::text
       from pg_database where datallowconn order by 1" postgres
}
confere_colacoes() {
  local c d
  c="$(colacoes)"; echo "$c" | sed 's/^/   banco gravada atual locale provedor: /'
  echo "$c" | awk '$2 != $3 {ruim=1} END {exit ruim}' || falha "versão de colação do banco difere da do sistema"
  for d in $(sql "select datname from pg_database where datallowconn" postgres); do
    [ "$(sql "select count(*) from pg_collation where collversion is not null and collversion <> pg_collation_actual_version(oid)" "$d")" = 0 ] \
      || falha "há colação com versão diferente no banco $d"
  done
}
confere_log() {
  local ruins
  ruins="$(docker logs "$id-pg" 2>&1 | grep -E '(ERROR|FATAL|PANIC|WARNING):|collation|not properly shut down|was interrupted' || true)"
  [ -z "$ruins" ] || { echo "$ruins" >&2; falha "o log da subida tem erro ou aviso"; }
}

echo "== 1. imagem antiga: volume novo com dados =="
sobe "$antiga"
sql "create role evolution login password 'pw-evo'"
sql "create database evolution owner evolution"
sql "create table conversa(txt text); create index on conversa(txt); insert into conversa values ('Olá'), ('ola'), ('Ólá'); alter table conversa owner to evolution" evolution
sobe_api
token="$(chama POST '/auth/cadastro?modo=token' '{"empresa":"Comércio Ensaio","nome":"Ana","email":"banco@nitrous.test","senha":"senha-do-ensaio-123"}' | jq -r .access_token)"
[ -n "$token" ] && [ "$token" != null ] || falha "o cadastro não devolveu token"
loja="$(chama GET /lojas "" "$token" | jq -r '.[0].id')"
for nome in "Ágata Çelik" "agata celik" "Zélia" "_Ana" "1º Mercado" "10 Irmãos" "2 Irmãos" "Ótica São João"; do
  chama POST /clientes "$(jq -nc --arg n "$nome" '{tipo_pessoa:"PF",nome:$n}')" "$token" >/dev/null
  chama POST /produtos "$(jq -nc --arg n "Produto $nome" --arg l "$loja" '{nome:$n,custo:"10,00",lojas:[{loja_id:$l,atual:"3"}]}')" "$token" >/dev/null
done
antes_cadastros="$(cadastros "$token")"
[ "$(echo "$antes_cadastros" | jq -s '.[0] | length')" -ge 8 ] || falha "os cadastros não apareceram na lista"
para_api
sql "create table ensaio_ordem(t text); create index on ensaio_ordem(t);
     insert into ensaio_ordem select x from unnest(array['a','A','á','â','ã','b','B','c','ç','Ç','e','é','ê','z','Z','_x','-a',' a','a b','ab','1','10','2','1º','ß','ss','ñ','n']) x;
     insert into ensaio_ordem select md5(g::text) from generate_series(1, 20000) g;
     insert into ensaio_ordem select chr(192 + (g % 190)) || md5(g::text) from generate_series(1, 5000) g; analyze"
tenant="$(sql "select id from tenants limit 1")"
antes="$(contagens)"; antes_evo="$(contagens evolution)"; antes_ordem="$(ordem)"
antes_libc="$(docker exec "$id-pg" dpkg-query -W -f '${Version}' libc6)"
docker exec -u postgres "$id-pg" pg_dump -d nitrous -Fc > "$tmp/antiga.dump"
echo "versão: $(sql 'select version()')"
confere_colacoes
antes_estado="$(estado)"
t0=$(date +%s%3N)
para_como_producao

echo "== 2. imagem nova no mesmo volume =="
sobe "$nova"
echo "fora do ar (parar a antiga e subir a nova, imagem já baixada): $(( $(date +%s%3N) - t0 )) ms"
confere_log
echo "versão: $(sql 'select version()')"
depois_libc="$(docker exec "$id-pg" dpkg-query -W -f '${Version}' libc6)"
echo "libc6: $antes_libc -> $depois_libc"
[ "$(sql "show server_version_num")" -ge 170012 ] && [ "$(sql "show server_version_num")" -lt 180000 ] || falha "versão do servidor fora do 17.12+"
[ "$(docker exec "$id-pg" awk '/^Uid:/{print $2}' /proc/1/status)" = "$(docker exec "$id-pg" id -u postgres)" ] || falha "o servidor não largou o root (gosu)"
docker exec "$id-pg" gosu --version
[ "$(sql "show archive_mode")" = "$(case "$linha" in *archive_mode=off*) echo off ;; *) echo on ;; esac)" ] || falha "archive_mode não é o do comando de produção"
confere_colacoes
igual "$antes" "$(contagens)" "a contagem das tabelas mudou"
echo "$antes_estado" | sed 's/^/   estado-banco.sh: /'
igual "$antes_estado" "$(estado)" "o retrato do banco (estado-banco.sh) mudou"
igual "$antes_evo" "$(contagens evolution)" "a contagem do banco evolution mudou"
igual "$antes_ordem" "$(ordem)" "a ordenação do texto mudou"
docker exec -u postgres "$id-pg" pg_amcheck --all --install-missing --heapallindexed || falha "amcheck achou índice incoerente"
echo "OK: tabelas, ordenação e índices iguais; colação sem versão nova."

echo "== papéis =="
[ "$(sql "select count(*) from pg_roles where rolname in ('nitrous_app','nitrous_sys') and not rolsuper and not rolbypassrls and rolcanlogin")" = 2 ] || falha "nitrous_app/nitrous_sys perderam os atributos"
[ "$(sql "select count(*) from pg_roles where rolname in ('nitrous_stats','evolution')")" = 2 ] || falha "faltam papéis"
igual "nitrous_app" "$(como nitrous_app pw-app 'select current_user')" "login do nitrous_app falhou"
igual "nitrous_sys" "$(como nitrous_sys pw-sys 'select current_user')" "login do nitrous_sys falhou"
igual "3" "$(como evolution pw-evo 'select count(*) from conversa' evolution)" "login do evolution falhou"
como nitrous_app senha-errada 'select 1' >/dev/null 2>&1 && falha "senha errada foi aceita"
igual "0" "$(como nitrous_app pw-app 'select count(*) from pessoas')" "sem tenant o nitrous_app enxergou linhas (RLS)"
n="$(sql "select count(*) from pessoas where tenant_id = '$tenant'")"
igual "$n" "$(como nitrous_app pw-app "select set_config('app.tenant_id', '$tenant', true); select count(*) from pessoas" | tail -1)" "com o tenant o nitrous_app não vê os seus cadastros"
[ "$n" -ge 8 ] || falha "esperava ao menos 8 pessoas"
echo "OK: login por senha e RLS ($n pessoas com o tenant, 0 sem)."

echo "== pg_dump e pg_restore =="
docker exec -u postgres "$id-pg" pg_dump -d nitrous -Fc > "$tmp/nova.dump"
for origem in antiga nova; do
  sql "create database restaurado_$origem" postgres
  docker exec -i -u postgres "$id-pg" pg_restore -d "restaurado_$origem" --exit-on-error < "$tmp/$origem.dump" || falha "pg_restore do dump da imagem $origem"
  igual "$antes" "$(contagens "restaurado_$origem")" "dump da imagem $origem restaurado com contagem diferente"
  sql "drop database restaurado_$origem" postgres
done
# Desastre: cluster NOVO na imagem nova (o init cria os papéis) e restauração do dump local, como em docs/PRODUCAO.md.
docker run -d --name "$id-dr" --network "$rede" "${ambiente[@]}" -v "$id-vol-dr:/var/lib/postgresql/data" "$nova" "${comando[@]}" >/dev/null
espera_banco "$id-dr"
docker exec -u postgres "$id-dr" psql -qc "create role nitrous_stats nologin; grant pg_read_all_stats to nitrous_stats"
docker exec -i -u postgres "$id-dr" pg_restore -d nitrous --exit-on-error < "$tmp/antiga.dump" || falha "pg_restore num cluster novo"
igual "$antes" "$(contagens nitrous "$id-dr")" "cluster novo com contagem diferente"
docker rm -fv "$id-dr" >/dev/null
echo "OK: dumps das duas imagens restauram (também num cluster novo)."

echo "== a API contra o volume atualizado =="
sobe_api
igual "$antes_cadastros" "$(cadastros "$(entra)")" "a API devolveu outros cadastros"
chama POST /clientes '{"tipo_pessoa":"PF","nome":"Depois da troca"}' "$(entra)" >/dev/null
para_api
depois="$(contagens)"
echo "OK: login e cadastros iguais, e a escrita funciona."
para_como_producao

echo "== 3. volta para a imagem antiga no mesmo volume =="
sobe "$antiga"
confere_log
confere_colacoes
igual "$depois" "$(contagens)" "a contagem mudou ao voltar para a imagem antiga"
sobe_api
[ "$(cadastros "$(entra)" | jq -s '.[0] | length')" -ge 9 ] || falha "na volta a API não mostra o cadastro feito na imagem nova"
para_api
para
echo "OK: a imagem antiga reabre o volume."

echo "== 4. WAL-G entre as duas imagens (S3 local) =="
sobe_s3 "$id-s3" "$rede" ensaio
ambiente_s3 "$id-s3" ensaio "$(openssl rand -base64 32)"
vol="$id-vol-walg"; docker volume create "$vol" >/dev/null
ambiente+=("${env_s3[@]}")
comando=()   # com o R2 ligado vale o CMD da imagem (archive_mode=on)
grava() {   # grava a linha e só volta quando o segmento de WAL dela está no bucket
  local seg
  sql "insert into t values ($1)" >/dev/null
  seg="$(sql "select pg_walfile_name(pg_switch_wal())")"
  for _ in $(seq 1 60); do
    [ "$(sql "select coalesce(last_archived_wal >= '$seg', false) from pg_stat_archiver")" = t ] && return 0
    sleep 1
  done
  falha "o WAL $seg não foi arquivado"
}
nitrous() { docker exec -u postgres "$id-pg" "$@"; }
sobe "$antiga"
sql "create table t(n int)"; grava 1
nitrous nitrous-backup >"$tmp/backup.log" 2>&1 || { cat "$tmp/backup.log"; falha "nitrous-backup na imagem antiga"; }
b1="$(nitrous wal-g backup-list --json | jq -r 'sort_by(.time) | last | .backup_name')"
grava 2
para
sobe "$nova"
grava 3
nitrous nitrous-backup >"$tmp/backup.log" 2>&1 || { cat "$tmp/backup.log"; falha "nitrous-backup na imagem nova sobre o prefixo da antiga"; }
grava 4
nitrous nitrous-backup-status || falha "nitrous-backup-status na imagem nova"
igual "2" "$(nitrous wal-g backup-list --json | jq length)" "esperava o backup das duas versões no bucket"
para
restaura() {   # $1 = imagem, resto = opções do nitrous-restore
  local img="$1" saida; shift
  docker volume rm -f "$id-vol-r" >/dev/null 2>&1 || true
  saida="$(docker run --rm --network "$rede" -u postgres "${env_s3[@]}" -e POSTGRES_USER=nitrous -e POSTGRES_DB=nitrous \
    -e "NITROUS_VERIFY_SQL=select n from t order by n" --entrypoint nitrous-restore -v "$id-vol-r:/var/lib/postgresql/data" "$img" --verify "$@" 2>&1)" \
    || { echo "$saida"; falha "nitrous-restore $* em $img"; }
  echo "$saida" | grep -E 'baixando|consulta:'
  echo "$saida" | grep -q '^consulta: 1,2,3,4$' || { echo "$saida"; falha "restauração incompleta: nitrous-restore $* em $img"; }
}
echo "-- imagem nova restaura o backup da antiga (WAL-G 3.0.9) e o próprio"
restaura "$nova" --backup "$b1"
restaura "$nova"
echo "-- imagem antiga restaura o backup gravado pela nova (caminho de volta)"
restaura "$antiga"
echo "OK: backups e chave compatíveis nos dois sentidos."

echo "== teste completo de restauração na imagem nova =="
bash deploy/backup/testar-restauracao-local.sh --image "$nova"

if [ "$scan" = 1 ]; then
  echo "== 5. Trivy =="
  bash scripts/seguranca.sh imagem "$nova"
fi
echo "OK: a troca da imagem do Postgres foi ensaiada."
