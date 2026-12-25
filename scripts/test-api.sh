#!/usr/bin/env bash
# Testes Go da API (Git Bash, Linux ou macOS). Rodam em Docker quando ele existe (no Windows, por causa do Smart App Control).
# No Linux, host.docker.internal vem do --add-host (o Docker Desktop já o resolve sozinho).
# Uso: scripts/test-api.sh [args do go test]   ex.: scripts/test-api.sh -run 'Vendas|Devolucao' ./internal/app/
# Banco de testes: troque com NITROUS_TEST_DB (padrão nitrous_test). Ex.: NITROUS_TEST_DB=nitrous_test_docs scripts/test-api.sh ./internal/fiscal/...
set -euo pipefail
raiz="$(cd "$(dirname "$0")/.." && pwd)"
args=("$@")
[ ${#args[@]} -eq 0 ] && args=(./...)
db="${NITROUS_TEST_DB:-nitrous_test}"
if [ -n "${CI:-}" ] || ! command -v docker >/dev/null; then
  cd "$raiz/api"
  NITROUS_TEST_DATABASE_ADMIN_URL="${NITROUS_TEST_DATABASE_ADMIN_URL:-postgres://nitrous:nitrous@localhost:5433/$db?sslmode=disable}" \
  NITROUS_TEST_DATABASE_URL="${NITROUS_TEST_DATABASE_URL:-postgres://nitrous_app:nitrous_app@localhost:5433/$db?sslmode=disable}" \
    go test -p 1 -count=1 "${args[@]}"
else
  # docs/ vai junto (só leitura): testes conferem arquivos gerados a partir do código, como docs/MCP-FERRAMENTAS.md.
  imagem="nitrous-test-go:1.27"
  docker image inspect "$imagem" >/dev/null 2>&1 || docker build -t "$imagem" -f "$raiz/deploy/test-go.Dockerfile" "$raiz/deploy"
  MSYS_NO_PATHCONV=1 docker run --rm -v "$raiz/api:/src" -v "$raiz/docs:/docs:ro" -w /src --add-host=host.docker.internal:host-gateway -v nitrous-gomod:/go/pkg/mod -v nitrous-gocache:/root/.cache/go-build \
    -e NITROUS_TEST_DATABASE_ADMIN_URL="postgres://nitrous:nitrous@host.docker.internal:5433/$db?sslmode=disable" \
    -e NITROUS_TEST_DATABASE_URL="postgres://nitrous_app:nitrous_app@host.docker.internal:5433/$db?sslmode=disable" \
    -e NITROUS_GERAR_ROTAS="${NITROUS_GERAR_ROTAS:-}" \
    "$imagem" go test -p 1 -count=1 "${args[@]}"
fi
