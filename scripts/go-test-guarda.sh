#!/usr/bin/env bash
# QUAL-31: executa um comando que emite eventos `go test -json` (como `scripts/test-api.sh -json ...` ou `go tool test2json ...`),
# imprime a saída legível no terminal via `scripts/lib/go-json-texto.mjs`, preserva o código de saída original do teste e,
# quando os testes passam (exit 0), roda `scripts/check-go-puladas.mjs` sobre o JSONL gravado.
# Uso: bash scripts/go-test-guarda.sh [--parcial] [--saida <arquivo>] [--teto <arquivo>] -- <comando...>
set -uo pipefail
raiz="$(cd "$(dirname "$0")/.." && pwd)"
parcial=""
saida=""
teto=""
while (($#)); do
  case "$1" in
    --parcial) parcial="--parcial"; shift ;;
    --saida) saida="$2"; shift 2 ;;
    --teto) teto="$2"; shift 2 ;;
    --) shift; break ;;
    *) break ;;
  esac
done
if (($# == 0)); then
  echo "ERRO: informe o comando de teste após --" >&2
  exit 2
fi
tmp=""
if [ -z "$saida" ]; then
  tmp="$(mktemp "${TMPDIR:-/tmp}/go-test-guarda.XXXXXX.jsonl")"
  saida="$tmp"
  trap 'rm -f "$tmp"' EXIT
else
  rm -f "$saida"
fi
"$@" | tee "$saida" | node "$raiz/scripts/lib/go-json-texto.mjs"
pipe=("${PIPESTATUS[@]}")
status="${pipe[0]}"
if [ "$status" -ne 0 ]; then
  exit "$status"
fi
if [ "${pipe[1]}" -ne 0 ] || [ "${pipe[2]}" -ne 0 ]; then
  exit 1
fi
args=()
[ -n "$parcial" ] && args+=("$parcial")
[ -n "$teto" ] && args+=(--teto "$teto")
args+=("$saida")
node "$raiz/scripts/check-go-puladas.mjs" "${args[@]}"
exit $?  # sem exec: o trap ainda apaga o arquivo temporário
