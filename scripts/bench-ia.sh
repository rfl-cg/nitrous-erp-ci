#!/usr/bin/env bash
# Benchmark da reserva de gasto de IA (§27: 3 ms no p95 com 50 mil linhas no mês). Só informa (linha «p95-ms»): não reprova a CI e não entra no
# ci-local. Uso: scripts/bench-ia.sh [repetições, padrão 500x]; banco de teste em NITROUS_TEST_DB, como o test-api.sh.
set -euo pipefail
exec bash "$(dirname "$0")/test-api.sh" -run '^$' -bench '^BenchmarkReservarIA$' -benchtime "${1:-500x}" -v ./internal/app/
