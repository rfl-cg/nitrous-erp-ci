#!/usr/bin/env bash
# Teste do MEL-01 com JSON gravado (sem rede): bash scripts/testes/sentry-issues.test.sh
set -u
AQUI="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TMP="$(mktemp -d)"; trap 'rm -rf "$TMP"' EXIT
OUT="$(SENTRY_FIXTURES="$AQUI/sentry-fixtures" NITROUS_CACHE="$TMP" bash "$AQUI/../sentry-issues.sh" 2>/dev/null)"
falhas=0
ok() { if grep -qF -- "$2" <<<"$OUT"; then echo "ok   $1"; else echo "FALHOU $1 (faltou: $2)"; falhas=$((falhas+1)); fi; }
nao() { if grep -qF -- "$2" <<<"$OUT"; then echo "FALHOU $1 (não devia ter: $2)"; falhas=$((falhas+1)); else echo "ok   $1"; fi; }
ok  "problema novo vira CRIAR"          "CRIAR NITROUS-API-10"
ok  "marcador no corpo"                 "sentry-id: NITROUS-API-10"
ok  "release e ambiente"                "**Release:** abc1234"
ok  "ambiente"                          "**Ambiente:** production"
ok  "frame do app"                      'internal/app/nota.go:88'
nao "frame de terceiros fora"           'vendor/x.go'
ok  "email removido"                    "[email]"
ok  "cpf removido"                      "[cpf]"
ok  "cnpj removido"                     "[cnpj]"
ok  "ip removido"                       "[ip]"
nao "email original some"               "joao@cliente.com"
nao "cpf original some"                 "123.456.789-09"
nao "ip original some"                  "10.1.2.3"
nao "duplicado não cria"                "CRIAR NITROUS-API-11"
ok  "regressão reabre"                  "REABRIR #6"
nao "fechada sem novo evento fica"      "NITROUS-API-12"
ok  "CSP do Cloudflare ignorado"        "IGNORAR NITROUS-WEB-4"
ok  "ResizeObserver ignorado"           "IGNORAR NITROUS-WEB-5"
nao "ruído não cria"                    "CRIAR NITROUS-WEB-4"
ok  "resumo no log"                     ""
grep -q "criar=1 reabrir=1 ignoradas=2" "$TMP/logs/sentry-issues.log" && echo "ok   contagens" || { echo "FALHOU contagens"; cat "$TMP/logs/sentry-issues.log"; falhas=$((falhas+1)); }
# sem token e sem fixtures: sai 0 e avisa
SENTRY_TOKEN_FILE="$TMP/nao-existe" NITROUS_CACHE="$TMP" bash "$AQUI/../sentry-issues.sh" 2>/dev/null; [ $? = 0 ] && echo "ok   sem token sai 0" || { echo "FALHOU sem token"; falhas=$((falhas+1)); }
grep -q "token do Sentry ausente" "$TMP/logs/sentry-issues.log" && echo "ok   aviso de token" || { echo "FALHOU aviso"; falhas=$((falhas+1)); }
# --- PII e neutralização (fixtures próprias) -------------------------------
FIXP="$AQUI/sentry-fixtures-pii"
OUTP="$(SENTRY_FIXTURES="$FIXP" NITROUS_CACHE="$TMP/pii" bash "$AQUI/../sentry-issues.sh" 2>/dev/null)"
OUT="$OUTP"
ok  "telefone com DDD removido"          "[telefone]"
nao "telefone original some"             "99999-8888"
nao "ipv6 original some"                 "2001:db8"
ok  "hora preservada"                    "12:29:26"
ok  "jwt removido"                       "[jwt]"
nao "jwt original some"                  "eyJhbGci"
ok  "chaves de API removidas"            "[segredo]"
nao "chave sentry some"                  "sntryu_abcdef"
nao "chave github some"                  "ghp_abcdef"
nao "chave sk some"                      "sk-abcdef"
ok  "cnpj alfanumérico removido"         "cnpj [cnpj] e [cnpj]"
nao "cnpj alfanumérico formatado some"   "12.ABC.345/01DE-35"
nao "cnpj alfanumérico sem pontos some"  "12ABC34501DE35"
ok  "token inteiro mascarado"            "seg1 token=[segredo] seg2"
ok  "bearer inteiro mascarado"           "seg2 Bearer=[segredo] seg3"
ok  "jwt inteiro mascarado"              "seg3 [jwt] ref"
nao "resto do segredo some"              "restOfSecretValueXYZ"
nao "resto do bearer some"               "MoreSecretBytesHere"
nao "resto do jwt some"                  "sigsigsig"
nao "menção sem notificar"               "@rafael"
ok  "menção com espaço invisível"        "$(printf '@\xe2\x80\x8b')"
ok  "referência neutralizada"            "# 42"
nao "referência original some"           "#42"
ok  "quebra de linha no título"          "linhaquebra"
[ "$(grep -c '^linhaquebra' <<<"$OUT")" = 0 ] && echo "ok   quebra não cria linha nova" || { echo "FALHOU quebra não cria linha nova"; falhas=$((falhas+1)); }
ok  "ambiente limpo"                     "**Ambiente:** [email]"
ok  "frame com cpf limpo"                "internal/app/cpf-[cpf].go:3"
nao "cpf do frame some"                  "123.456.789-09"
# --- mesma tabela de PII do Go (DUP-113): o def limpar do jq dá a mesma saída que observ.RedigirPII ---
CASOS="$AQUI/../../api/internal/platform/observ/testdata/pii-casos.tsv"
JQ_DEF="$(awk '/^def limpar:/,/^  else \. end;/' "$AQUI/../sentry-issues.sh")"
ncasos=0
while IFS=$'\t' read -r entrada esperada || [ -n "$entrada" ]; do
  case "$entrada" in ''|'#'*) continue ;; esac
  ncasos=$((ncasos+1))
  obtida="$(jq -nr --arg s "$entrada" "$JQ_DEF \$s | limpar")"
  [ "$obtida" = "$esperada" ] || { echo "FALHOU pii-casos: $entrada -> $obtida (esperado $esperada)"; falhas=$((falhas+1)); }
done <"$CASOS"
[ "$ncasos" -ge 20 ] && echo "ok   pii-casos.tsv ($ncasos casos)" || { echo "FALHOU pii-casos.tsv com $ncasos casos"; falhas=$((falhas+1)); }
# lock: outra execução segurando o lock sai 0 sem fazer nada
LK="$TMP/lock"; mkdir -p "$LK"
( exec 9>"$LK/sentry-issues.lock"; flock 9; sleep 3 ) & sleep 0.5
SAIDA_LOCK="$(SENTRY_FIXTURES="$AQUI/sentry-fixtures" NITROUS_CACHE="$LK" bash "$AQUI/../sentry-issues.sh" 2>/dev/null)"; RC_LOCK=$?
wait
[ "$RC_LOCK" = 0 ] && [ -z "$SAIDA_LOCK" ] && grep -q "outra sincronia" "$LK/logs/sentry-issues.log" && echo "ok   lock evita execução concorrente" || { echo "FALHOU lock"; falhas=$((falhas+1)); }
# estado inválido: avisa e segue
EST="$TMP/estado"; mkdir -p "$EST"; printf '{nao json' >"$EST/sentry-issues-estado.json"
SENTRY_FIXTURES="$AQUI/sentry-fixtures" NITROUS_CACHE="$EST" bash "$AQUI/../sentry-issues.sh" >/dev/null 2>&1; RC_EST=$?
[ "$RC_EST" = 0 ] && grep -q "estado inválido" "$EST/logs/sentry-issues.log" && echo "ok   estado inválido avisa e segue" || { echo "FALHOU estado inválido"; falhas=$((falhas+1)); }
# limites: Sentry com 100 problemas e GitHub com 1000 issues avisam
LIM="$TMP/limites"; mkdir -p "$LIM/cache"
jq -n '[range(100) | {id:(.+200|tostring), shortId:("NITROUS-LIM-"+(.|tostring)), title:"t", culprit:"c", project:{slug:"x"}, lastSeen:"2026-11-30T12:00:00Z", count:"1", userCount:0}]' >"$LIM/issues.json"
jq -n '[range(1000) | {number:., state:"OPEN", closedAt:null, body:"x"}]' >"$LIM/gh-issues.json"
SENTRY_FIXTURES="$LIM" NITROUS_CACHE="$LIM/cache" bash "$AQUI/../sentry-issues.sh" >/dev/null 2>&1
grep -q "no limite de 100" "$LIM/cache/logs/sentry-issues.log" && grep -q "no limite de 1000" "$LIM/cache/logs/sentry-issues.log" \
  && echo "ok   avisos de limite" || { echo "FALHOU avisos de limite"; falhas=$((falhas+1)); }
[ "$falhas" = 0 ] && echo "TUDO OK" || { echo "$falhas falha(s)"; exit 1; }
