#!/usr/bin/env bash
# Cópia dos arquivos enviados (fotos de produtos, anexos) do volume nitrous_prod_uploads para o bucket R2, na pasta uploads/.
# Só COPIA arquivos novos (nunca apaga nada no bucket). Roda na VPS, todo dia (veja deploy/backup/nitrous-backup.cron).
# Reaproveita as credenciais do contêiner do Postgres (AWS_*, WALG_S3_PREFIX) e a MESMA chave do backup do banco (WALG_LIBSODIUM_KEY):
# não há segredo novo para guardar. Os arquivos saem CIFRADOS (rclone crypt: conteúdo em NaCl secretbox e nomes cifrados), com uma
# senha derivada da chave do banco (sha256 com um rótulo próprio, para as duas cifras não usarem a mesma chave crua).
# Sem a chave (ou com chave errada) o script falha antes de enviar ou de restaurar qualquer coisa.
#
# Restaurar: uploads-backup.sh --restaurar   (copia do bucket de volta para o volume; não sobrescreve arquivos que já existem)
# Variáveis: NITROUS_PG_CONTAINER (padrão nitrous-postgres), NITROUS_UPLOADS_VOLUME (padrão nitrous_prod_uploads),
#            NITROUS_S3_PROVIDER (padrão Cloudflare; Other para um S3 local de ensaio), NITROUS_S3_NETWORK (rede Docker, só em ensaio),
#            NITROUS_RCLONE_IMAGE.
set -euo pipefail

container="${NITROUS_PG_CONTAINER:-nitrous-postgres}"
volume="${NITROUS_UPLOADS_VOLUME:-nitrous_prod_uploads}"
rclone_img="${NITROUS_RCLONE_IMAGE:-rclone/rclone:1.69.1}"
modo="copiar"
[ "${1:-}" = "--restaurar" ] && modo="restaurar"

envs="$(docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$container")"
pega() { printf '%s\n' "$envs" | sed -n "s/^$1=//p" | head -1; }
prefixo="$(pega WALG_S3_PREFIX)"            # s3://bucket/pg
bucket="${prefixo#s3://}"; bucket="${bucket%%/*}"
[ -n "$bucket" ] || { echo "Não consegui descobrir o bucket em WALG_S3_PREFIX." >&2; exit 1; }

chave="$(pega WALG_LIBSODIUM_KEY)"
if [ -z "$chave" ] || [ "$(printf '%s' "$chave" | base64 -d 2>/dev/null | wc -c)" != 32 ]; then
  echo "ERRO: chave do backup ausente ou errada: WALG_LIBSODIUM_KEY não está definida no contêiner $container (base64 de 32 bytes). Os uploads NÃO são enviados em claro." >&2
  exit 1
fi

docker volume inspect "$volume" >/dev/null 2>&1 || { echo "Volume $volume não existe (a API ainda não subiu?)." >&2; exit 1; }

# As chaves do R2 vão por arquivo 600 (--env-file), nunca como -e na linha de comando: -e aparece em `ps` e no histórico do shell.
# (O --env-file não impede `docker inspect` do contêiner do rclone enquanto ele roda: as variáveis continuam no ambiente dele.)
envfile="$(mktemp)"; chmod 600 "$envfile"; trap 'rm -f "$envfile"' EXIT
{
  echo "RCLONE_CONFIG_R2_TYPE=s3"
  echo "RCLONE_CONFIG_R2_PROVIDER=${NITROUS_S3_PROVIDER:-Cloudflare}"
  echo "RCLONE_CONFIG_R2_ACCESS_KEY_ID=$(pega AWS_ACCESS_KEY_ID)"
  echo "RCLONE_CONFIG_R2_SECRET_ACCESS_KEY=$(pega AWS_SECRET_ACCESS_KEY)"
  echo "RCLONE_CONFIG_R2_ENDPOINT=$(pega AWS_ENDPOINT)"
  echo "RCLONE_CONFIG_R2_NO_CHECK_BUCKET=true"
} > "$envfile"

run() {
  docker run --rm ${NITROUS_S3_NETWORK:+--network "$NITROUS_S3_NETWORK"} --env-file "$envfile" "$@"
}

# Remoto cifrado UPL: por cima de R2:<bucket>/uploads. O rclone exige as senhas "ofuscadas" (rclone obscure).
deriva() { printf 'nitrous-uploads-v1:%s:%s' "$1" "$chave" | sha256sum | cut -d' ' -f1; }
ofusca() { printf '%s' "$1" | docker run --rm -i --entrypoint rclone "$rclone_img" obscure -; }   # senha por stdin: fora do `ps` e do Cmd do contêiner
{
  echo "RCLONE_CONFIG_UPL_TYPE=crypt"
  echo "RCLONE_CONFIG_UPL_REMOTE=R2:$bucket/uploads"
  echo "RCLONE_CONFIG_UPL_PASSWORD=$(ofusca "$(deriva senha)")"
  echo "RCLONE_CONFIG_UPL_PASSWORD2=$(ofusca "$(deriva sal)")"
  echo "RCLONE_CONFIG_UPL_FILENAME_ENCRYPTION=standard"
} >> "$envfile"

# Canário: arquivo conhecido, cifrado com a chave, que prova que ela abre o que está no bucket (sem ele um copy com chave errada
# "funcionaria" listando zero arquivos). Estado: 0 = abre; 1 = não existe e a pasta está vazia; 2 = há objetos que a chave não abre.
marca="nitrous-uploads-canario-v1"
canario() {
  local lido
  if lido="$(run "$rclone_img" cat UPL:.nitrous-canario 2>/dev/null)" && [ "$lido" = "$marca" ]; then return 0; fi
  if [ -z "$(run "$rclone_img" lsf R2:"$bucket"/uploads --max-depth 1 2>/dev/null | head -1)" ]; then return 1; fi
  return 2
}
rc=0; canario || rc=$?

if [ "$rc" = 2 ]; then
  echo "ERRO: chave do backup ausente ou errada: ela não abre os uploads que já estão no bucket. Nada foi enviado nem restaurado." >&2
  exit 1
fi
if [ "$modo" = "restaurar" ] && [ "$rc" = 1 ]; then
  echo "ERRO: não há uploads cifrados no bucket (pasta uploads/ vazia ou backup feito sem a chave). Nada foi restaurado." >&2
  exit 1
fi
if [ "$modo" = "copiar" ] && [ "$rc" = 1 ]; then
  printf '%s' "$marca" | run -i "$rclone_img" rcat UPL:.nitrous-canario
fi

if [ "$modo" = "copiar" ]; then
  run -v "$volume:/data:ro" "$rclone_img" copy /data UPL: --transfers 4 --stats-one-line -v
else
  run -v "$volume:/data" "$rclone_img" copy UPL: /data --exclude ".nitrous-canario" --ignore-existing --transfers 4 --stats-one-line -v
  # o rclone roda como root; a API roda como 65532 e precisa ler e gravar nesses arquivos
  docker run --rm -v "$volume:/data" --entrypoint chown "$rclone_img" -R 65532:65532 /data
fi
