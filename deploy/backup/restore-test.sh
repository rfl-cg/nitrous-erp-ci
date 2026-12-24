#!/usr/bin/env bash
# Teste de restauração do banco: baixa o último backup base + o WAL do R2 para um volume DESCARTÁVEL,
# sobe uma instância privada (sem rede e sem arquivar WAL, então não toca a produção), confere o banco e apaga tudo.
# Rode na VPS (ou em qualquer máquina com Docker) pelo menos uma vez por mês, e depois do primeiro backup.
#
#   deploy/backup/restore-test.sh                                    último estado disponível
#   deploy/backup/restore-test.sh --time "2026-11-10 14:30:00-03:00"    ponto no tempo (precisa de WAL até esse instante)
#   deploy/backup/restore-test.sh --env-file /caminho/walg.env       credenciais de um arquivo, se o contêiner de produção não existir
#   deploy/backup/restore-test.sh --cadeia --time "2026-11-10 14:30:00-03:00"
#                                                                    teste da CADEIA: restaura a um instante e depois o último estado, e confere
#                                                                    que a segunda não herdou o alvo da primeira (nitrous-restore-cadeia)
#
# Por padrão lê imagem e credenciais (WALG_*, AWS_*) do contêiner nitrous-postgres, parado ou não.
#   --network REDE   rede Docker do contêiner de teste (só para um S3 local, como num ensaio; o R2 é público e não precisa)
# Variáveis: NITROUS_PG_CONTAINER (nome do contêiner, padrão nitrous-postgres), NITROUS_PG_IMAGE (imagem do Postgres+WAL-G).
set -euo pipefail

container="${NITROUS_PG_CONTAINER:-nitrous-postgres}"
imagem="${NITROUS_PG_IMAGE:-}"
envfile=""
rede=()
args=()
cadeia=0
while [ $# -gt 0 ]; do
  case "$1" in
    --env-file) envfile="$2"; shift 2 ;;
    --image) imagem="$2"; shift 2 ;;
    --network) rede=(--network "$2"); shift 2 ;;
    --cadeia) cadeia=1; shift ;;
    *) args+=("$1"); shift ;;
  esac
done

tmp="$(mktemp)"; chmod 600 "$tmp"
vol="nitrous-restore-test-$$"
limpar() { rm -f "$tmp"; docker volume rm -f "$vol" >/dev/null 2>&1 || true; }
trap limpar EXIT

if [ -n "$envfile" ]; then
  cp "$envfile" "$tmp"
else
  docker inspect "$container" >/dev/null 2>&1 || { echo "Contêiner $container não existe. Use --env-file e --image." >&2; exit 1; }
  docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$container" | grep -E '^(WALG_|AWS_|POSTGRES_USER=|POSTGRES_DB=|PGUSER=|PGDATABASE=)' > "$tmp" || true
  [ -n "$imagem" ] || imagem="$(docker inspect -f '{{.Config.Image}}' "$container")"
fi
[ -n "$imagem" ] || { echo "Informe a imagem com --image ou NITROUS_PG_IMAGE." >&2; exit 1; }
grep -q '^WALG_S3_PREFIX=' "$tmp" || { echo "WALG_S3_PREFIX não encontrado nas credenciais." >&2; exit 1; }

echo "Imagem: $imagem"
docker volume create "$vol" >/dev/null
# --entrypoint: pula o entrypoint do Postgres (que iniciaria um servidor). O volume novo herda o dono postgres da imagem.
if [ "$cadeia" = 1 ]; then
  docker run --rm "${rede[@]}" -u postgres --env-file "$tmp" --entrypoint nitrous-restore-cadeia -v "$vol:/var/lib/postgresql/data" "$imagem" "${args[@]}"
else
  docker run --rm "${rede[@]}" -u postgres --env-file "$tmp" --entrypoint nitrous-restore -v "$vol:/var/lib/postgresql/data" "$imagem" --verify "${args[@]}"
fi
echo "Teste de restauração concluído e volume descartável removido."
