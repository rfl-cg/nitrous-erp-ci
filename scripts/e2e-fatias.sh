#!/usr/bin/env bash
# E2E da CI local por perfil do Playwright, com resultado salvo e retomada (o E2E inteiro leva 5 a 8 h; duas travas da máquina em
# 17/12/2026 o reiniciaram do zero). Chamado pelo scripts/ci-local.sh dentro de `env "${PILHA_E2E[@]}"`; roda a partir da raiz.
#   bash scripts/e2e-fatias.sh rodar <rotulo>    roda os perfis, um de cada vez, e junta os relatórios em e2e/test-results/relatorio.json
#   bash scripts/e2e-fatias.sh limpar <rotulo>   apaga o estado desta rodada (e o de rodadas com mais de 7 dias)
# Estado em ${CI_LOCAL_ESTADO_DIR:-~/nitrous-cache/ci-estado}/<rotulo>-<commit>[-sujo<hash>][-a<hash dos args>]/ (fora de e2e/test-results,
# que o Playwright apaga a cada execução): <perfil>.json = relatório do perfil; <perfil>.ok = o perfil terminou com código 0.
# O commit entra na chave (com a árvore suja e os argumentos, se houver), então uma retomada nunca mistura código diferente.
# CI_LOCAL_RETOMAR=1: pula os perfis com .ok e repete só os que falharam ou foram interrompidos (o perfil inteiro: o `--last-failed`
#   não serve, porque uma execução interrompida não lista os testes que nem chegaram a rodar). Sem a variável, parte do zero
#   (apaga o estado antigo da chave), mas já grava o estado para uma retomada depois de uma trava.
# CI_LOCAL_E2E_ARGS segue valendo: com --project nele, roda UMA fatia só, como antes; sem --project, os args vão em cada perfil.
# CI_LOCAL_E2E_CMD troca o comando do Playwright (teste da retomada com um falso; padrão `npx playwright test`).
set -euo pipefail
RAIZ=${E2E_FATIAS_RAIZ:-$(cd "$(dirname "$0")/.." && pwd)}
cd "$RAIZ"
AUX="$(cd "$(dirname "$0")" && pwd)/e2e-fatias.mjs"
CMD=${1:-rodar}
ROTULO=$(printf %s "${2:-$(git rev-parse --abbrev-ref HEAD 2>/dev/null || echo ci)}" | tr -c 'a-zA-Z0-9_\n-' '_')
BASE=${CI_LOCAL_ESTADO_DIR:-$HOME/nitrous-cache/ci-estado}
ARGS=${CI_LOCAL_E2E_ARGS:-}

SHA=${E2E_FATIAS_COMMIT:-$(git rev-parse HEAD 2>/dev/null || echo semgit)}
SUJO=""; ARGSH=""
if [ -z "${E2E_FATIAS_COMMIT:-}" ] && [ -n "$(git status --porcelain --untracked-files=no 2>/dev/null)" ]; then SUJO="-sujo$(git diff HEAD | sha1sum | cut -c1-8)"; fi
[ -n "$ARGS" ] && ARGSH="-a$(printf %s "$ARGS" | sha1sum | cut -c1-8)"
DIR="$BASE/$ROTULO-$SHA$SUJO$ARGSH"

podar() { [ -d "$BASE" ] && find "$BASE" -mindepth 1 -maxdepth 1 -type d -mtime +7 -exec rm -rf {} + 2>/dev/null || true; }

if [ "$CMD" = limpar ]; then rm -rf "$DIR"; podar; exit 0; fi
[ "$CMD" = rodar ] || { echo "uso: e2e-fatias.sh rodar|limpar <rotulo>" >&2; exit 2; }

if [[ " $ARGS " == *" --project"* ]]; then PERFIS=(args); SO_ARGS=1
else mapfile -t PERFIS < <(node "$AUX" perfis e2e/playwright.config.ts); SO_ARGS=""; fi
# mapfile não propaga a falha do node: sem perfis nada rodaria e o resumo sairia "verde".
[ "${#PERFIS[@]}" -gt 0 ] && [ -n "${PERFIS[0]}" ] || { echo "ERRO: nenhum perfil achado em e2e/playwright.config.ts" >&2; exit 1; }
# Argumentos sem --project (um spec, p.ex.) valem em cada perfil, e o perfil que não tem o spec (desktop-only no celular) sairia com
# "No tests found" e código 1; --pass-with-no-tests deixa passar, e o `finalizar` reprova se NENHUM perfil rodou teste algum (spec digitado errado).
SEM_TESTES=""; [ -z "$SO_ARGS" ] && [ -n "$ARGS" ] && SEM_TESTES="--pass-with-no-tests"

podar
[ -n "${CI_LOCAL_RETOMAR:-}" ] || rm -rf "$DIR"
mkdir -p "$DIR"
echo "estado do E2E: $DIR (perfis: ${PERFIS[*]}${CI_LOCAL_RETOMAR:+; retomando})"

RETOMADOS=()
for p in "${PERFIS[@]}"; do
  if [ -f "$DIR/$p.ok" ] && [ -s "$DIR/$p.json" ]; then
    echo "=== E2E perfil $p: já verde neste commit, pulado (CI_LOCAL_RETOMAR)"; RETOMADOS+=("$p"); continue
  fi
  rm -f "$DIR/$p.ok" "$DIR/$p.json"
  echo; echo "=== E2E perfil $p ($(date +%H:%M:%S))"
  rm -f e2e/test-results/relatorio.json
  proj=(); [ -n "$SO_ARGS" ] || proj=("--project=$p")
  rc=0
  # PLAYWRIGHT_JSON_OUTPUT_FILE vence o outputFile do config; _NAME e a cópia abaixo cobrem versões que não leem o primeiro.
  # shellcheck disable=SC2086  # CMD e ARGS são palavras separadas por espaço, como sempre foi o CI_LOCAL_E2E_ARGS
  (cd e2e && PLAYWRIGHT_JSON_OUTPUT_FILE="$DIR/$p.json" PLAYWRIGHT_JSON_OUTPUT_NAME="$DIR/$p.json" ${CI_LOCAL_E2E_CMD:-npx playwright test} ${proj[@]+"${proj[@]}"} $SEM_TESTES $ARGS) || rc=$?
  if [ ! -s "$DIR/$p.json" ] && [ -s e2e/test-results/relatorio.json ]; then cp e2e/test-results/relatorio.json "$DIR/$p.json"; fi
  if [ "$rc" -eq 0 ] && [ -s "$DIR/$p.json" ]; then touch "$DIR/$p.ok"
  elif [ "$rc" -eq 0 ]; then echo "=== E2E perfil $p: código 0, mas sem relatório JSON (conta como não rodado)"
  else echo "=== E2E perfil $p: reprovado (código $rc)"; fi
  # O Playwright apaga e2e/test-results (traces, capturas) e reescreve o playwright-report a cada perfil: guarda os do perfil que falhou.
  if [ ! -f "$DIR/$p.ok" ]; then
    rm -rf "$DIR/artefatos-$p"; mkdir -p "$DIR/artefatos-$p"
    [ -d e2e/test-results ] && cp -r e2e/test-results "$DIR/artefatos-$p/test-results" 2>/dev/null || true
    [ -d e2e/playwright-report ] && cp -r e2e/playwright-report "$DIR/artefatos-$p/playwright-report" 2>/dev/null || true
    echo "=== E2E perfil $p: traces, capturas e relatório HTML guardados em $DIR/artefatos-$p"
  fi
done

mkdir -p e2e/test-results
retomados=$(IFS=,; echo "${RETOMADOS[*]:-}")
perfis=$(IFS=,; echo "${PERFIS[*]}")
echo; echo "=== E2E: resumo"
node "$AUX" finalizar "$DIR" e2e/test-results/relatorio.json "--perfis=$perfis" "--retomados=$retomados"
