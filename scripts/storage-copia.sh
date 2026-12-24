#!/usr/bin/env bash
# STO-01: copia os arquivos do volume de uploads (disco) para o bucket S3/R2 que a API vai usar com NITROUS_STORAGE_DRIVER=s3.
# Idempotente (pula o que já está igual), confere o SHA-256 de cada objeto e nunca apaga nada no bucket. Rode antes de trocar o
# driver e de novo logo depois, para pegar o que entrou no intervalo. Roda um contêiner descartável da imagem da API
# (`nitrous storage-copia`), com o volume só para leitura; as chaves vão por arquivo 600 montado, nunca por -e.
#
# As chaves são lidas na subida da API: trocar as chaves exige reiniciar (kamal deploy/restart); este script lê de novo a cada rodada.
# Na rodada final (depois de trocar o driver) use --verificar.
# Uso: scripts/storage-copia.sh [--simular] [--verificar]
# Variáveis: NITROUS_IMAGE (imagem da API, obrigatória), NITROUS_S3_CREDENCIAIS (arquivo 600 no host com AWS_ACCESS_KEY_ID e
#            AWS_SECRET_ACCESS_KEY, obrigatório), NITROUS_S3_ENDPOINT, NITROUS_S3_BUCKET (obrigatórias), NITROUS_S3_PREFIX,
#            NITROUS_S3_REGION, NITROUS_UPLOADS_VOLUME (padrão nitrous_prod_uploads), NITROUS_S3_NETWORK (rede Docker, só em ensaio),
#            NITROUS_S3_PERMITIR_LOCAL=1 (MinIO local; ignorado com NITROUS_ENV=prod).
set -euo pipefail

: "${NITROUS_IMAGE:?informe NITROUS_IMAGE (a imagem da API)}"
: "${NITROUS_S3_CREDENCIAIS:?informe NITROUS_S3_CREDENCIAIS (arquivo 600 com as chaves)}"
: "${NITROUS_S3_ENDPOINT:?informe NITROUS_S3_ENDPOINT}"
: "${NITROUS_S3_BUCKET:?informe NITROUS_S3_BUCKET}"
volume="${NITROUS_UPLOADS_VOLUME:-nitrous_prod_uploads}"

perm="$(stat -c '%a' "$NITROUS_S3_CREDENCIAIS")"
[ "${perm: -2}" = "00" ] || { echo "ERRO: $NITROUS_S3_CREDENCIAIS precisa ter permissão 600 (tem $perm)." >&2; exit 1; }
docker volume inspect "$volume" >/dev/null 2>&1 || { echo "Volume $volume não existe." >&2; exit 1; }

exec docker run --rm --user 0:0 --cap-drop ALL --read-only --security-opt no-new-privileges ${NITROUS_S3_NETWORK:+--network "$NITROUS_S3_NETWORK"} \
  -v "$volume":/data/uploads:ro \
  -v "$NITROUS_S3_CREDENCIAIS":/run/secrets/s3:ro \
  -e NITROUS_ENV="${NITROUS_ENV:-prod}" \
  -e NITROUS_UPLOAD_DIR=/data/uploads \
  -e NITROUS_S3_CREDENCIAIS_FILE=/run/secrets/s3 \
  -e NITROUS_S3_ENDPOINT -e NITROUS_S3_BUCKET \
  ${NITROUS_S3_PREFIX:+-e NITROUS_S3_PREFIX} ${NITROUS_S3_REGION:+-e NITROUS_S3_REGION} \
  ${NITROUS_S3_PERMITIR_LOCAL:+-e NITROUS_S3_PERMITIR_LOCAL} \
  "$NITROUS_IMAGE" storage-copia "$@"
