#!/usr/bin/env bash
# Teste de regressão da RESTAURAÇÃO, sem tocar produção: sobe um S3 local (LocalStack) e um Postgres com WAL-G, faz DOIS backups
# base com o alvo entre eles e confere que a restauração em ponto no tempo
#   - escolhe o backup base que terminou ANTES do alvo (e não o mais recente) e
#   - NÃO traz a linha gravada depois do alvo;
#   - recebe o alvo COM fuso (-03:00, como o operador digita em Brasília) e o normaliza para UTC uma vez (I-11), e recusa
#     dd/mm/aaaa e horário sem fuso sem baixar nada;
# depois roda o teste em cadeia (restore-test.sh --cadeia). Cobre o defeito em que `wal-g backup-list --json` sem --detail
# não traz finish_time e o script escolhia sempre o último backup.
# CRIPTOGRAFIA (I-07): tudo roda com WALG_LIBSODIUM_KEY. O teste prova que (a) os objetos do S3 NÃO contêm um texto marcador gravado no
# banco (e que o marcador seria visível num backup sem cifra, o controle positivo), (b) sem a chave o backup e o arquivamento de WAL
# falham alto, (c) a restauração com a chave devolve os dados, (d) sem a chave ou com chave errada a restauração falha ANTES de tocar
# no volume (restaurar-banco.sh deixa o volume e não cria cópia), e (e) o backup dos uploads (uploads-backup.sh) também sai cifrado
# (nem o conteúdo nem o nome do arquivo aparecem no S3) e restaura com a chave, e falha sem ela ou com chave errada.
#
#   deploy/backup/testar-restauracao-local.sh [--image IMAGEM_DO_POSTGRES] [--s3-image IMAGEM_S3]
# Sem --image, constrói deploy/postgres. Exige Docker e curl. Apaga tudo o que cria (contêineres, rede, volumes).
set -euo pipefail
cd "$(dirname "$0")/../.."
export MSYS_NO_PATHCONV=1   # Git Bash no Windows: não converter caminhos como /var/lib em C:/...
. deploy/backup/comum-ensaio.sh

s3img="localstack/localstack:3.8"
imagem=""
while [ $# -gt 0 ]; do
  case "$1" in
    --image) imagem="$2"; shift 2 ;;
    --s3-image) s3img="$2"; shift 2 ;;
    *) echo "argumento desconhecido: $1" >&2; exit 2 ;;
  esac
done

id="nitrous-rt-$$"
rede="$id-net"
limpar() { docker rm -fv "$id-pg" "$id-pgx" "$id-pgy" "$id-pgz" "$id-s3" >/dev/null 2>&1 || true; docker volume rm -f $(docker volume ls -q --filter "name=$id-") >/dev/null 2>&1 || true; rm -rf "${baixados:-/nonexistent}" "${envf:-}"; docker network rm "$rede" >/dev/null 2>&1 || true; [ "${construida:-0}" = 1 ] && docker rmi -f "$imagem" >/dev/null 2>&1 || true; }
trap limpar EXIT
falha() { echo "FALHOU: $*" >&2; exit 1; }
baixados=""; envf=""
chave="$(openssl rand -base64 32)"; chave_errada="$(openssl rand -base64 32)"
marcador="MARCADOR-SUPER-SECRETO-I07"
construida=0
if [ -z "$imagem" ]; then imagem="$id-pg"; docker build -q -t "$imagem" deploy/postgres >/dev/null; construida=1; fi

docker network create "$rede" >/dev/null
sobe_s3 "$id-s3" "$rede" restauracao "$s3img"
ambiente_s3 "$id-s3" restauracao "$chave"
docker run -d --name "$id-pg" --network "$rede" -e POSTGRES_USER=nitrous -e POSTGRES_DB=nitrous -e POSTGRES_PASSWORD=pw1 \
  -e NITROUS_APP_DB_PASSWORD=pw2 -e PGUSER=nitrous -e PGDATABASE=nitrous "${env_s3[@]}" "$imagem" >/dev/null
sql() { docker exec -u postgres "$id-pg" psql -Atc "$1"; }
# Grava e fecha o segmento de WAL em comandos SEPARADOS: num psql -c com dois comandos o switch roda antes do commit, e a linha
# só chegaria ao R2 no próximo archive_timeout.
grava() { sql "insert into t values ($1)" >/dev/null; sql "select pg_switch_wal()" >/dev/null; }
for _ in $(seq 1 60); do sleep 2; sql "select 1" >/dev/null 2>&1 && [ "$(sql "select count(*) from pg_roles where rolname='nitrous_app'" 2>/dev/null)" = 1 ] && break; done

sql "create table segredo(txt text)" >/dev/null; sql "insert into segredo select '$marcador ' || repeat('cliente-confidencial ', 50) from generate_series(1,200)" >/dev/null
sql "create table t(n int)" >/dev/null; sql "insert into t values (1),(2)" >/dev/null; sql "select pg_switch_wal()" >/dev/null
docker exec -u postgres "$id-pg" nitrous-backup >/dev/null 2>&1               # backup base B1
sleep 2; grava 3; sleep 3
# T1: entre B1 e B2, escrito como o operador o digita: horário de Brasília com -03:00 (a origem sobe com timezone=America/Sao_Paulo; o --verify herda UTC do initdb).
alvo="$(sql "select to_char(now() at time zone 'America/Sao_Paulo', 'YYYY-MM-DD HH24:MI:SS') || '-03:00'")"
alvo_esperado="$(sql "select to_char(('$alvo'::timestamptz) at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS') || '+00'")"
sleep 3; grava 4; sleep 2
docker exec -u postgres "$id-pg" nitrous-backup >/dev/null 2>&1               # backup base B2 (posterior ao alvo)
sleep 2; grava 5; sleep 4
echo "== chave: sem ela o backup e o arquivamento de WAL falham alto =="
saida="$(docker exec -u postgres -e WALG_LIBSODIUM_KEY= "$id-pg" nitrous-backup 2>&1)" && falha "nitrous-backup SEM a chave deveria falhar"
echo "$saida" | grep -q "chave do backup ausente ou errada" || { echo "$saida"; falha "mensagem de chave ausente não apareceu no nitrous-backup"; }
docker exec -u postgres -e WALG_LIBSODIUM_KEY= "$id-pg" nitrous-wal-push /dev/null >/dev/null 2>&1 && falha "nitrous-wal-push SEM a chave deveria falhar"
saida="$(docker exec -u postgres -e "WALG_LIBSODIUM_KEY=$chave_errada" "$id-pg" nitrous-backup 2>&1)" && falha "nitrous-backup com chave ERRADA deveria falhar (o bucket já tem o canário da chave certa)"
echo "$saida" | grep -q "chave do backup ausente ou errada" || { echo "$saida"; falha "mensagem de chave errada não apareceu no nitrous-backup"; }
echo "OK: sem a chave (ou com outra) o backup recusa gravar."

echo "alvo T1 = $alvo (linhas 1,2,3 antes; 4 e 5 depois; dois backups base, B2 posterior ao alvo)"
[ "$(docker exec -u postgres "$id-pg" wal-g backup-list --json | grep -o backup_name | wc -l)" = 2 ] || { echo "FALHOU: esperava 2 backups base no bucket" >&2; exit 1; }

vol="$id-vol"
docker volume create "$vol" >/dev/null
restaura() {
  docker volume rm -f "$vol" >/dev/null 2>&1 || true; docker volume create "$vol" >/dev/null
  docker run --rm --network "$rede" -u postgres "${env_s3[@]}" -e POSTGRES_USER=nitrous -e POSTGRES_DB=nitrous \
    -e "NITROUS_VERIFY_SQL=select n from t order by n" --entrypoint nitrous-restore -v "$vol:/var/lib/postgresql/data" "$imagem" --verify "$@"
}
echo "== restaurando a $alvo =="
saida="$(restaura --time "$alvo" 2>&1)" || { echo "$saida"; echo "FALHOU: a restauração a um instante falhou" >&2; docker volume rm -f "$vol" >/dev/null; exit 1; }
echo "$saida" | grep -E "instante pedido|baixando|consulta:|recovery stopping|last completed"
echo "$saida" | grep -q "instante pedido: $alvo = $alvo_esperado (UTC)" || { echo "FALHOU: o alvo $alvo deveria virar $alvo_esperado (UTC)" >&2; docker volume rm -f "$vol" >/dev/null; exit 1; }
echo "$saida" | grep -q "^consulta: 1,2,3$" || { echo "FALHOU: depois do alvo T1 só deveriam existir as linhas 1,2,3 (a 4 e a 5 são posteriores)" >&2; docker volume rm -f "$vol" >/dev/null; exit 1; }
echo "OK: ponto no tempo devolveu 1,2,3 (as linhas posteriores ao alvo não voltaram)."

echo "== formatos recusados (sem baixar nada) =="
for ruim in "10/11/2026 14:30" "${alvo%-03:00}"; do
  if saida="$(restaura --time "$ruim" 2>&1)"; then echo "$saida"; echo "FALHOU: --time '$ruim' deveria ser recusado" >&2; docker volume rm -f "$vol" >/dev/null; exit 1; fi
  echo "$saida" | grep -q "baixando" && { echo "FALHOU: --time '$ruim' recusado só depois de começar a baixar" >&2; docker volume rm -f "$vol" >/dev/null; exit 1; }
  echo "$saida" | grep -q "ERRO: instante inválido" || { echo "$saida"; echo "FALHOU: mensagem de formato ausente para '$ruim'" >&2; docker volume rm -f "$vol" >/dev/null; exit 1; }
  echo "OK: '$ruim' recusado."
done

echo "== restaurando o último estado =="
saida="$(restaura 2>&1)"; echo "$saida" | grep -E "baixando|consulta:"
echo "$saida" | grep -q "^consulta: 1,2,3,4,5$" || { echo "FALHOU: o último estado deveria ter 1,2,3,4,5" >&2; docker volume rm -f "$vol" >/dev/null; exit 1; }
docker volume rm -f "$vol" >/dev/null

echo "== teste em cadeia =="
NITROUS_PG_CONTAINER="$id-pg" bash deploy/backup/restore-test.sh --network "$rede" --image "$imagem" --cadeia --time "$alvo"
# ---------------------------------------------------------------- criptografia (I-07)
# Baixa TODOS os objetos de um prefixo do S3 local por HTTP (curl, sem passar pelo WAL-G) para uma pasta e devolve quantos eram.
baixa_objetos() {   # $1 = prefixo, $2 = pasta destino
  local chaves k n=0
  mkdir -p "$2"
  chaves="$(curl -s "http://127.0.0.1:$porta/restauracao?list-type=2&max-keys=1000&prefix=$1" | grep -o '<Key>[^<]*</Key>' | sed 's/<[^>]*>//g' || true)"
  while IFS= read -r k; do
    [ -n "$k" ] || continue
    n=$((n+1)); curl -s -o "$2/obj-$n" "http://127.0.0.1:$porta/restauracao/$k"
    printf '%s\n' "$k" >> "$2/chaves.txt"
  done <<<"$chaves"
  echo "$n"
}
baixados="$(mktemp -d)"

echo "== o S3 não pode ter o texto do banco em claro =="
n="$(baixa_objetos pg/ "$baixados/cifrado")"
[ "$n" -gt 5 ] || falha "esperava objetos do backup no S3 local (veio $n)"
grep -q "pg/nitrous-canario" "$baixados/cifrado/chaves.txt" || falha "o canário da chave não está no bucket"
if grep -rlaF "$marcador" "$baixados/cifrado" >/dev/null; then falha "o texto marcador do banco APARECE em claro nos objetos do S3 (backup sem criptografia)"; fi
if grep -rlaF "cliente-confidencial" "$baixados/cifrado" >/dev/null; then falha "texto de cliente apareceu em claro nos objetos do S3"; fi
echo "OK: $n objetos do S3 baixados e conferidos: nenhum contém '$marcador'."

# Controle positivo: o marcador TEM de chegar ao backup. Compressão (zstd) já esconde o texto sem cifra nenhuma, então "não achei no
# objeto" não prova a cifra. Provas: (1) nenhum objeto .zst do prefixo cifrado começa com o número mágico do zstd (28 b5 2f fd): se
# começasse, seria só compressão; (2) decifrando com a chave (wal-g st cat --decrypt --decompress) os dados do backup base, o marcador
# aparece em texto aberto: ele estava lá, e só a cifra o escondia.
for f in "$baixados"/cifrado/obj-*; do
  [ "$(head -c 4 "$f" | od -An -tx1 | tr -d ' \n')" != "28b52ffd" ] || falha "objeto $(basename "$f") do prefixo cifrado começa com o número mágico do zstd: é compressão sem cifra"
done
achou=0
while IFS= read -r k; do
  case "$k" in pg/basebackups_005/*tar_partitions/*) ;; *) continue ;; esac
  if docker exec -u postgres "$id-pg" wal-g st cat --decrypt --decompress "${k#pg/}" 2>/dev/null | grep -aF "$marcador" >/dev/null; then achou=1; break; fi   # sem -q: com pipefail o SIGPIPE do wal-g reprovaria
done < "$baixados/cifrado/chaves.txt"
[ "$achou" = 1 ] || falha "controle positivo: decifrando o backup base o marcador não aparece; a prova de ausência não vale"
echo "OK: controle positivo: nenhum objeto cifrado começa com o magic do zstd, e decifrado com a chave o marcador aparece no backup base."

echo "== restaurar-banco.sh: sem a chave ou com chave errada falha ANTES de tocar no volume =="
envf="$(mktemp)"; chmod 600 "$envf"
env_arquivo() {   # $1 = linha da chave (ou vazio)
  { printf '%s\n' WALG_S3_PREFIX=s3://restauracao/pg "AWS_ENDPOINT=http://$id-s3:4566" AWS_ACCESS_KEY_ID=test AWS_SECRET_ACCESS_KEY=test AWS_REGION=us-east-1 \
      AWS_S3_FORCE_PATH_STYLE=true WALG_COMPRESSION_METHOD=zstd POSTGRES_USER=nitrous POSTGRES_DB=nitrous; [ -z "$1" ] || printf '%s\n' "$1"; } > "$envf"
}
pgd="$id-pgd"
docker volume create "$pgd" >/dev/null
docker run --rm -v "$pgd:/d" --entrypoint sh "$imagem" -c 'echo dados-originais > /d/PG_VERSION_SENTINELA'
restaurar_banco() { NITROUS_PG_CONTAINER="$id-nenhum" NITROUS_RESTORE_NETWORK="$rede" bash deploy/backup/restaurar-banco.sh --yes --env-file "$envf" --image "$imagem" --volume "$pgd" "$@"; }
volume_intacto() {
  [ "$(docker run --rm -v "$pgd:/d" --entrypoint sh "$imagem" -c 'cat /d/PG_VERSION_SENTINELA; ls -A /d | wc -l' | paste -sd,)" = "dados-originais,1" ] || falha "o volume foi alterado por uma restauração que deveria ter parado"
  [ -z "$(docker volume ls -q --filter "name=${pgd}_antigo")" ] || falha "foi criada cópia do volume (${pgd}_antigo_...) numa restauração que deveria ter parado"
}
env_arquivo ""
saida="$(restaurar_banco 2>&1)" && { echo "$saida"; falha "restaurar-banco.sh sem a chave deveria falhar"; }
echo "$saida" | grep -q "chave do backup ausente ou errada" || { echo "$saida"; falha "restaurar-banco.sh sem a chave: faltou a mensagem 'chave do backup ausente ou errada'"; }
volume_intacto
echo "OK: sem a chave: recusou com mensagem clara e o volume ficou intacto."
env_arquivo "WALG_LIBSODIUM_KEY=$chave_errada"
saida="$(restaurar_banco 2>&1)" && { echo "$saida"; falha "restaurar-banco.sh com chave errada deveria falhar"; }
echo "$saida" | grep -q "chave do backup ausente ou errada" || { echo "$saida"; falha "restaurar-banco.sh com chave errada: faltou a mensagem"; }
volume_intacto
echo "OK: com chave errada: recusou com mensagem clara e o volume ficou intacto."

# nitrous-restore direto (restore-test.sh e o contêiner descartável) tem a mesma trava
env_err_s3=("${env_s3[@]}")
for i in "${!env_err_s3[@]}"; do case "${env_err_s3[$i]}" in WALG_LIBSODIUM_KEY=*) env_err_s3[$i]="WALG_LIBSODIUM_KEY=$chave_errada" ;; esac; done
saida="$(docker run --rm --network "$rede" -u postgres "${env_err_s3[@]}" -e POSTGRES_USER=nitrous -e POSTGRES_DB=nitrous --entrypoint nitrous-restore -v "$pgd:/var/lib/postgresql/data" "$imagem" --verify 2>&1)" \
  && falha "nitrous-restore com chave errada deveria falhar"
echo "$saida" | grep -q "chave do backup ausente ou errada" || { echo "$saida"; falha "nitrous-restore: faltou a mensagem de chave"; }
echo "OK: nitrous-restore com chave errada falha antes de baixar."

echo "== restaurar-banco.sh com a chave certa restaura e guarda o volume antigo =="
env_arquivo "WALG_LIBSODIUM_KEY=$chave"
restaurar_banco >/dev/null 2>&1 || falha "restaurar-banco.sh com a chave certa falhou"
docker run --rm -v "$pgd:/d" --entrypoint sh "$imagem" -c 'test -f /d/PG_VERSION && test -f /d/recovery.signal' || falha "o volume restaurado não tem o banco"
[ -n "$(docker volume ls -q --filter "name=${pgd}_antigo")" ] || falha "a cópia do volume antigo não foi guardada"
echo "OK: restauração real com a chave preencheu o volume e guardou o conteúdo anterior."

# ---------------------------------------------------------------- uploads cifrados
echo "== uploads: backup cifrado, sem texto nem nome em claro, restaura com a chave =="
up="$id-up"; up2="$id-up2"
docker volume create "$up" >/dev/null; docker volume create "$up2" >/dev/null
docker run --rm -v "$up:/d" --entrypoint sh "$imagem" -c 'mkdir -p /d/produtos && echo "conteudo MARCADOR-UPLOAD-I07 foto" > /d/produtos/foto-MARCADOR-UPLOAD-I07.txt'
# contêineres só para guardar o ambiente (o script lê as variáveis por docker inspect): um sem a chave e um com chave errada
env_sem=("${env_s3[@]}"); env_err=("${env_s3[@]}")
for i in "${!env_sem[@]}"; do
  case "${env_sem[$i]}" in WALG_LIBSODIUM_KEY=*) env_sem[$i]="NITROUS_SEM_CHAVE=1"; env_err[$i]="WALG_LIBSODIUM_KEY=$chave_errada" ;; esac
done
docker create --name "$id-pgx" "${env_sem[@]}" "$imagem" >/dev/null
docker create --name "$id-pgy" "${env_err[@]}" "$imagem" >/dev/null
uploads() { local c="$1" v="$2"; shift 2; NITROUS_PG_CONTAINER="$c" NITROUS_UPLOADS_VOLUME="$v" NITROUS_S3_PROVIDER=Other NITROUS_S3_NETWORK="$rede" bash deploy/backup/uploads-backup.sh "$@"; }

saida="$(uploads "$id-pgx" "$up" 2>&1)" && falha "uploads-backup.sh SEM a chave deveria falhar"
echo "$saida" | grep -q "chave do backup ausente ou errada" || { echo "$saida"; falha "uploads sem a chave: faltou a mensagem"; }
[ "$(baixa_objetos uploads/ "$baixados/semchave")" = 0 ] || falha "o backup de uploads sem chave gravou algo no bucket"
uploads "$id-pg" "$up" >/dev/null 2>&1 || falha "uploads-backup.sh com a chave falhou"
n="$(baixa_objetos uploads/ "$baixados/up")"; [ "$n" -ge 2 ] || falha "esperava o arquivo e o canário dos uploads no S3 (veio $n)"
if grep -rlaF "MARCADOR-UPLOAD-I07" "$baixados/up" >/dev/null; then falha "o conteúdo do upload aparece em claro no S3"; fi
if grep -qF "MARCADOR-UPLOAD-I07" "$baixados/up/chaves.txt" || grep -qF "foto-" "$baixados/up/chaves.txt"; then falha "o NOME do upload aparece em claro no S3"; fi
echo "OK: $n objetos de uploads no S3, sem o texto nem o nome em claro."

saida="$(uploads "$id-pgy" "$up2" --restaurar 2>&1)" && falha "restauração de uploads com chave errada deveria falhar"
echo "$saida" | grep -q "chave do backup ausente ou errada" || { echo "$saida"; falha "uploads com chave errada: faltou a mensagem"; }
saida="$(uploads "$id-pgx" "$up2" --restaurar 2>&1)" && falha "restauração de uploads sem chave deveria falhar"
[ "$(docker run --rm -v "$up2:/d" --entrypoint sh "$imagem" -c 'ls -A /d | wc -l')" = 0 ] || falha "uma restauração de uploads que deveria ter parado escreveu no volume"
uploads "$id-pg" "$up2" --restaurar >/dev/null 2>&1 || falha "restauração de uploads com a chave falhou"
[ "$(docker run --rm -v "$up2:/d" --entrypoint sh "$imagem" -c 'cat /d/produtos/foto-MARCADOR-UPLOAD-I07.txt')" = "conteudo MARCADOR-UPLOAD-I07 foto" ] || falha "o upload restaurado não confere"
echo "OK: uploads restaurados com a chave (conteúdo igual); sem a chave ou com outra, falham sem restaurar nada."

# ---------------------------------------------------------------- WAL com chave errada sobre bucket cifrado
# Um Postgres com OUTRA chave válida (formato certo) sobre o mesmo bucket não pode enviar WAL: o archive_command confere o canário.
# Sem WALG_PREVENT_WAL_OVERWRITE aqui, para a falha vir da chave e não da trava de sobrescrita. Roda por último: se a trava
# falhasse, o WAL do bucket seria sobrescrito.
echo "== arquivamento de WAL com chave errada sobre o bucket cifrado =="
lista_wal() { curl -s "http://127.0.0.1:$porta/restauracao?list-type=2&max-keys=1000&prefix=pg/wal_005/" | grep -o '<Key>[^<]*</Key>\|<ETag>[^<]*</ETag>' | sort | md5sum | cut -d' ' -f1; }
antes="$(lista_wal)"
env_z=(); for ((i=0; i<${#env_err_s3[@]}; i+=2)); do case "${env_err_s3[$((i+1))]}" in WALG_PREVENT_WAL_OVERWRITE=*) ;; *) env_z+=("${env_err_s3[$i]}" "${env_err_s3[$((i+1))]}") ;; esac; done   # pares "-e VAR=valor"
docker run -d --name "$id-pgz" --network "$rede" -e POSTGRES_USER=nitrous -e POSTGRES_DB=nitrous -e POSTGRES_PASSWORD=pw1 \
  -e NITROUS_APP_DB_PASSWORD=pw2 -e PGUSER=nitrous -e PGDATABASE=nitrous "${env_z[@]}" "$imagem" >/dev/null
sqlz() { docker exec -u postgres "$id-pgz" psql -Atc "$1"; }
for _ in $(seq 1 60); do sleep 2; [ "$(sqlz "select count(*) from pg_roles where rolname='nitrous_app'" 2>/dev/null)" = 1 ] && break; done
sqlz "create table z(n int)" >/dev/null; sqlz "insert into z values (1)" >/dev/null; sqlz "select pg_switch_wal()" >/dev/null
falhas=0
for _ in $(seq 1 30); do
  falhas="$(sqlz "select failed_count from pg_stat_archiver")"
  [ "${falhas:-0}" -gt 0 ] && break
  sleep 2
done
[ "${falhas:-0}" -gt 0 ] || falha "o Postgres com chave errada NÃO falhou ao arquivar (failed_count=0): enviou WAL ilegível ao bucket"
[ "$(sqlz "select archived_count from pg_stat_archiver")" = 0 ] || falha "o Postgres com chave errada arquivou WAL no bucket"
[ "$(lista_wal)" = "$antes" ] || falha "o WAL do bucket mudou com um Postgres de chave errada"
docker logs "$id-pgz" 2>&1 | grep -q "chave do backup ausente ou errada" || falha "o log do Postgres não mostra a mensagem de chave errada do archive_command"
echo "OK: com chave errada o arquivamento falha (failed_count=$falhas) e o bucket não recebeu nenhum WAL novo."

echo "OK: restauração em ponto no tempo e em cadeia verificadas, com backup criptografado."
