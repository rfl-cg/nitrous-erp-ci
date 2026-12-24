#!/usr/bin/env bash
# Constrói a imagem do Postgres com WAL-G, varre com o Trivy e SÓ ENTÃO publica no registry (a mesma imagem varrida). O Kamal não
# constrói acessórios, então isto roda uma vez antes do primeiro deploy e de novo quando a imagem mudar (Postgres, Debian ou WAL-G).
#
#   deploy/postgres/publicar.sh <REGISTRY>/nitrous-postgres:17.12-walg3.0.10
#   ENSAIAR=1 deploy/postgres/publicar.sh <etiqueta>   também ensaia a troca com ESTA imagem antes de publicar
#                                                      (deploy/backup/testar-atualizacao-banco.sh; é um teste pesado)
#
# Antes: docker login no registry. Use uma etiqueta NOVA e a MESMA em config/deploy.yml (accessories.postgres.image).
set -euo pipefail
tag="${1:?Informe a etiqueta completa, ex.: ghcr.io/SEU-USUARIO/nitrous-postgres:17.12-walg3.0.10}"
cd "$(dirname "$0")/../.."
# --pull e --no-cache: sem eles uma camada antiga do `apt-get upgrade` seria reaproveitada e a imagem sairia sem as correções.
docker build --pull --no-cache --platform linux/amd64 -t "$tag" deploy/postgres
log="$(mktemp)"; trap 'rm -f "$log"' EXIT
bash scripts/seguranca.sh imagem "$tag" 2>&1 | tee "$log"
# O seguranca.sh só avisa quando não consegue varrer; para publicar, sem varredura não serve.
if grep -qE 'varredura NÃO feita|segurança pulada' "$log"; then echo "ERRO: a imagem não foi varrida; nada publicado." >&2; exit 1; fi
if [ -n "${ENSAIAR:-}" ]; then bash deploy/backup/testar-atualizacao-banco.sh --image "$tag" --sem-scan; fi
docker push "$tag"
echo "Publicado: $(docker image inspect -f '{{index .RepoDigests 0}}' "$tag")"
