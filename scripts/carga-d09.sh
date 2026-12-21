#!/usr/bin/env bash
# D-09: teste de carga com volume real. Semeia uma empresa de teste (2 lojas), sobe a API própria numa porta livre e mede
# os endpoints quentes (api/cmd/carga). SÓ roda em banco de teste local (nitrous_test_*); o próprio comando recusa o resto.
#
#   bash scripts/carga-d09.sh semear               # cria o banco, aplica as migrations (sobe a API), semeia
#   bash scripts/carga-d09.sh medir <rótulo>       # sobe a API, mede e grava docs/modulos/d09-medicao-<rótulo>.md
#   bash scripts/carga-d09.sh ciclo                # antes e depois dos índices (D09_API_REF=HEAD~N: commit sem a 1529)
#   bash scripts/carga-d09.sh explain              # medição curta com auto_explain ligado (planos lentos no log do Postgres)
#
# PERF-02: `medir` confere o p95 de cada cenário e a taxa de erro (< 0,5%) com o orçamento de docs/PERFORMANCE.md e SAI COM ERRO se
# estourar (o relatório é gravado de qualquer jeito). D09_FATOR multiplica os tetos (a massa do semear é 4x a da CI: use 3 a 4);
# D09_SEM_ORCAMENTO=1 só mede, como antes. A rodada da CI é o teste TestCargaOrcamentoLatencia (GitHub, `testa-gh.sh`).
#
# Pesado: rode SEMPRE pela fila da máquina, como unidade do systemd:
#   systemd-run --user --unit=d09-semear -p MemoryMax=6G -p CPUQuota=250% vaga-teste bash scripts/carga-d09.sh semear
# Variáveis: D09_DB (nitrous_test_d09), D09_PORTA (18481), D09_N (60 requisições por cenário), D09_C (10 simultâneas, máx. 20),
# D09_SAIDA (pasta dos relatórios e logs; padrão /tmp/d09), D09_EXTRA (opções extras do `carga medir`, ex.: -widgets ou -so painel).
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$HOME/.local/opt/go/bin:$PATH"
DB=${D09_DB:-nitrous_test_d09}
PORTA=${D09_PORTA:-18481}
N=${D09_N:-60}
C=${D09_C:-10}
SAIDA=${D09_SAIDA:-/tmp/d09}
case "$DB" in nitrous_test_?*|nitrous_e2e_?*) ;; *) echo "recusado: banco '$DB' não é de teste"; exit 2;; esac
mkdir -p "$SAIDA"
PSQL="docker exec -i nitrous-dev-postgres-1 psql -U nitrous -q -v ON_ERROR_STOP=1"
ADMIN="postgres://nitrous:nitrous@127.0.0.1:5433/$DB?sslmode=disable"
API_BIN="$SAIDA/api"
CARGA_BIN="$SAIDA/carga"

# D09_API_REF=<ref git>: compila a API desse commit (para medir o "antes" sem os índices e correções do depois); o comando carga é sempre o atual.
build() {
  (cd api && nice -n 15 env GOMAXPROCS=2 GOFLAGS=-p=2 go build -o "$CARGA_BIN" ./cmd/carga)
  if [ -n "${D09_API_REF:-}" ]; then
    rm -rf "$SAIDA/src" && mkdir -p "$SAIDA/src" && git archive "$D09_API_REF" api | tar -x -C "$SAIDA/src"
    (cd "$SAIDA/src/api" && nice -n 15 env GOMAXPROCS=2 GOFLAGS=-p=2 go build -o "$API_BIN" ./cmd/nitrous)
  else
    (cd api && nice -n 15 env GOMAXPROCS=2 GOFLAGS=-p=2 go build -o "$API_BIN" ./cmd/nitrous)
  fi
}
INDICES="lancamentos_pessoa_receber_idx lancamentos_resumo_idx lancamento_baixas_saldo_idx pedidos_venda_resumo_idx pedidos_orcamento_resumo_idx notas_fiscais_resumo_idx"

PID=""
parar() { [ -n "$PID" ] && kill "$PID" 2>/dev/null && wait "$PID" 2>/dev/null || true; PID=""; }
trap parar EXIT

subir_api() {
  NITROUS_ENV=dev NITROUS_HTTP_ADDR=":$PORTA" \
  NITROUS_DATABASE_URL="postgres://nitrous_app:nitrous_app@127.0.0.1:5433/$DB?sslmode=disable" \
  NITROUS_DATABASE_ADMIN_URL="$ADMIN" \
  NITROUS_DATABASE_SYS_URL="postgres://nitrous_sys:nitrous_sys@127.0.0.1:5433/$DB?sslmode=disable" \
  NITROUS_JWT_SECRET=dev-secret-troque-em-producao-0123456789 NITROUS_LIMITE_IP_POR_MIN=1000000 \
  NITROUS_AI_FAKE=true NITROUS_CONSULTAS_FAKE=true NITROUS_MAPAS_FAKE=true NITROUS_NFSE_SIMULADO=1 NITROUS_FISCAL_EMISSOR=simulado \
  NITROUS_BANCOS_API_SIMULADO=1 NITROUS_AI_MONITOR_FALSO=1 NITROUS_DFE_INTERVALO_MIN=0 NITROUS_WHATSAPP_PROVEDOR=simulado \
  nice -n 5 "$API_BIN" >"$SAIDA/api-$1.log" 2>&1 &
  PID=$!
  for _ in $(seq 1 90); do curl -sf "http://127.0.0.1:$PORTA/readyz" >/dev/null && return 0; sleep 2; done
  tail -20 "$SAIDA/api-$1.log"; echo "API não subiu"; exit 1
}

fase=${1:-}
case "$fase" in
semear)
  $PSQL -d postgres -c "SELECT 1 FROM pg_database WHERE datname='$DB'" -At | grep -q 1 || $PSQL -d postgres -c "CREATE DATABASE $DB"
  build; subir_api semear
  "$CARGA_BIN" semear -api "http://127.0.0.1:$PORTA" -admin-url "$ADMIN" 2>&1 | tee "$SAIDA/semear.log"
  ;;
medir)
  rotulo=${2:?rótulo (antes|depois)}
  build; subir_api "medir-$rotulo"
  ORC="-orcamento -orcamento-fator ${D09_FATOR:-1}"; [ -n "${D09_SEM_ORCAMENTO:-}" ] && ORC=""
  $PSQL -d "$DB" -c "VACUUM ANALYZE"
  "$CARGA_BIN" medir -api "http://127.0.0.1:$PORTA" -c "$C" -n "$N" -rotulo "$rotulo" -saida "$SAIDA/medicao-$rotulo.md" $ORC ${D09_EXTRA:-} 2>&1 | tee "$SAIDA/medicao-$rotulo.log"; [ "${PIPESTATUS[0]}" = 0 ]
  ;;
ciclo)
  # antes (API do commit D09_API_REF, sem os índices) e depois (API atual, que aplica a migration 1529): mesma carga, mesma máquina.
  : "${D09_API_REF:?commit anterior à 1529 (ex.: HEAD~1)}"
  for ix in $INDICES; do $PSQL -d "$DB" -c "DROP INDEX IF EXISTS $ix"; done
  $PSQL -d "$DB" -c "DELETE FROM goose_db_version WHERE version_id = 535"
  TENANT=$(docker exec -i nitrous-dev-postgres-1 psql -U nitrous -d "$DB" -Atc 'select id from tenants limit 1')
  planos() { # $1 = antes|depois: roda duas vezes e guarda a segunda (cache quente)
    sed "s/__TENANT__/$TENANT/" scripts/carga-d09-planos.sql >"$SAIDA/planos.sql"
    $PSQL -d "$DB" -f "$SAIDA/planos.sql" >/dev/null; $PSQL -d "$DB" -f "$SAIDA/planos.sql" >"$SAIDA/planos-$1.txt"
  }
  # O «antes» é lento de propósito (sem índices): só mede. O orçamento vale para o «depois»; se ele estourar, os planos e os
  # tamanhos ainda são gravados e o ciclo sai com erro no fim.
  D09_SEM_ORCAMENTO=1 bash "$0" medir antes; planos antes
  saiu=0; env -u D09_API_REF bash "$0" medir depois || saiu=$?
  $PSQL -d "$DB" -c "SELECT indexrelname, pg_size_pretty(pg_relation_size(indexrelid)) AS tamanho FROM pg_stat_user_indexes WHERE indexrelname IN ('lancamentos_pessoa_receber_idx','lancamentos_resumo_idx','lancamento_baixas_saldo_idx','pedidos_venda_resumo_idx','pedidos_orcamento_resumo_idx','notas_fiscais_resumo_idx')" >"$SAIDA/indices-tamanhos.txt"
  planos depois
  exit "$saiu"
  ;;
explain)
  # auto_explain no banco de teste: o Postgres registra o plano real (ANALYZE, BUFFERS) de toda consulta acima de 120 ms.
  $PSQL -d postgres -c "ALTER DATABASE $DB SET session_preload_libraries = 'auto_explain'" \
    -c "ALTER DATABASE $DB SET auto_explain.log_min_duration = '120ms'" -c "ALTER DATABASE $DB SET auto_explain.log_analyze = on" \
    -c "ALTER DATABASE $DB SET auto_explain.log_buffers = on" -c "ALTER DATABASE $DB SET auto_explain.log_nested_statements = on"
  build; subir_api explain
  inicio=$(date -u +%Y-%m-%dT%H:%M:%SZ)
  "$CARGA_BIN" medir -api "http://127.0.0.1:$PORTA" -c 2 -n "${D09_N_EXPLAIN:-8}" -mistura 0 -rotulo explain -saida "$SAIDA/medicao-explain.md" 2>&1 | tee "$SAIDA/medicao-explain.log"
  docker logs --since "$inicio" nitrous-dev-postgres-1 2>&1 | grep -A60 "duration:.*plan:" >"$SAIDA/planos-lentos.log" || true
  $PSQL -d postgres -c "ALTER DATABASE $DB RESET session_preload_libraries" -c "ALTER DATABASE $DB RESET ALL"
  echo "planos lentos: $SAIDA/planos-lentos.log"
  ;;
*) sed -n 2,12p "$0"; exit 2;;
esac
