#!/usr/bin/env bash
# MEL-01: sincroniza problemas do Sentry com issues do GitHub (rótulo `sentry`).
# Roda local, chamado pelo despertador de 30 min do orquestrador. Idempotente.
#
#   bash scripts/sentry-issues.sh [--simular] [--max N]
#
# Sem token, sem rede ou com erro do Sentry/GitHub: registra no log e sai com 0.
# Variáveis (todas opcionais):
#   SENTRY_TOKEN_FILE  padrão ~/.config/nitrous/sentry-token (só leitura)
#   SENTRY_ORG         padrão nitrous-kf
#   SENTRY_HOST        padrão de.sentry.io (região UE)
#   GH_REPO            padrão rfl-cg/nitrous-erp
#   NITROUS_CACHE      padrão ~/nitrous-cache (estado e logs)
#   SENTRY_IGNORAR     lista versionada de ruído (padrão api/internal/plataforma/sentry-ignorar.json: a mesma que a API
#                      embute para os alertas do console; não crie outra cópia)
#   SENTRY_FIXTURES    pasta com JSON gravado: não usa rede; força --simular (testes)
set -uo pipefail

AQUI="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SIMULAR=0; MAX_CRIAR=10
while [ $# -gt 0 ]; do
  case "$1" in
    --simular) SIMULAR=1 ;;
    --max) MAX_CRIAR="${2:-10}"; shift ;;
    *) echo "uso: $0 [--simular] [--max N]" >&2; exit 2 ;;
  esac
  shift
done

TOKEN_FILE="${SENTRY_TOKEN_FILE:-$HOME/.config/nitrous/sentry-token}"
ORG="${SENTRY_ORG:-nitrous-kf}"
HOST="${SENTRY_HOST:-de.sentry.io}"
REPO="${GH_REPO:-rfl-cg/nitrous-erp}"
CACHE="${NITROUS_CACHE:-$HOME/nitrous-cache}"
IGNORAR="${SENTRY_IGNORAR:-$AQUI/../api/internal/plataforma/sentry-ignorar.json}"
FIX="${SENTRY_FIXTURES:-}"
[ -n "$FIX" ] && SIMULAR=1
LOG="$CACHE/logs/sentry-issues.log"
ESTADO="$CACHE/sentry-issues-estado.json"
mkdir -p "$CACHE/logs"

log() { printf '%s %s\n' "$(date -Is)" "$*" | tee -a "$LOG" >&2; }
saida() { printf '%s\n' "$*"; }

# uma execução por vez (o despertador pode se sobrepor à anterior)
exec 9>"$CACHE/sentry-issues.lock"
flock -n 9 || { log "outra sincronia em andamento; saindo sem fazer nada"; exit 0; }

command -v jq >/dev/null || { log "jq não encontrado; nada a fazer"; exit 0; }
if [ -z "$FIX" ]; then
  if [ ! -r "$TOKEN_FILE" ]; then
    log "token do Sentry ausente em $TOKEN_FILE (crie-o: veja docs/modulos/observabilidade.md, «Sincronia Sentry → GitHub»); nada a fazer"
    exit 0
  fi
  command -v gh >/dev/null || { log "gh não encontrado; nada a fazer"; exit 0; }
fi

# --- acesso ao Sentry (read-only) -----------------------------------------
sentry_get() { # $1 = caminho depois de /api/0
  if [ -n "$FIX" ]; then
    case "$1" in
      */issues/\?*) cat "$FIX/issues.json" ;;
      */events/latest/) local id="${1%/events/latest/}"; cat "$FIX/evento-${id##*/}.json" 2>/dev/null || echo '{}' ;;
      *) echo '{}' ;;
    esac
    return 0
  fi
  local tentativa corpo cab code
  for tentativa in 1 2; do
    cab="$(mktemp)"
    corpo="$(curl -sS --max-time 30 -D "$cab" \
      --config <(printf 'header = "Authorization: Bearer %s"\n' "$(tr -d '\n\r ' <"$TOKEN_FILE")") \
      "https://$HOST/api/0$1" 2>>"$LOG")" || { rm -f "$cab"; return 1; }
    code="$(awk 'NR==1{print $2}' "$cab")"
    if [ "$code" = "429" ] && [ "$tentativa" = 1 ]; then
      local espera; espera="$(awk 'tolower($1)=="retry-after:"{gsub(/\r/,"");print $2}' "$cab")"
      rm -f "$cab"; sleep "${espera:-5}"; continue
    fi
    rm -f "$cab"
    [ "${code:-0}" -ge 200 ] && [ "${code:-0}" -lt 300 ] || { log "Sentry respondeu HTTP ${code:-?} em $1"; return 1; }
    printf '%s' "$corpo"; return 0
  done
  return 1
}

# --- filtro jq: remoção de dados pessoais ---------------------------------
# Mesma lista de api/internal/platform/observ/pii.go (RedigirPII, DUP-111): padrão novo lá entra aqui também.
# A tabela api/internal/platform/observ/testdata/pii-casos.tsv (DUP-113) é conferida aqui (sentry-issues.test.sh) e no Go
# (pii_test.go): mesma entrada, mesma saída. Telefone e IP: dígito colado antes ou depois não deixa mascarar; letra deixa.
# Fronteira ASCII como no Go (ROB-47): o `\b` do RE2 só conhece [0-9A-Za-z_]; o do jq (Oniguruma) é Unicode e não via fronteira
# junto de «é», «ç»… Por isso aqui não há `\b`: «(?<![0-9A-Za-z_])» e «(?![0-9A-Za-z_])», fora de todo «(?i)» (dentro dele o
# Oniguruma iguala «ſ» e «K» (Kelvin) a «s» e «k», e a fronteira deixaria de ser a do Go). No CNPJ alfanumérico o primeiro
# caractere pode ser «ſ»/«K», que para o Go não é de palavra (ROB-50): o CNPJ com fronteira ASCII (a do `\b` do Go, inclusive «ſ»/«K»
# depois de uma letra) fica no lugar de sempre, e um último gsub, depois do IPv6, mascara o CNPJ que começa por «ſ»/«K» e sobrou
# à vista, como o ramo final de pii.go: só pega o que os padrões de antes deixaram, então nada que o Go mascarava deixa de ser.
# O valor do bearer/token tem «ſ» e «K» escritos na classe (\u017f\u212a), porque no Go o `(?i)` já os traz.
read -r -d '' JQ_LIMPAR <<'JQ'
def limpar:
  if type == "string" then
    gsub("(?i)[a-z0-9.!#$%&'*+/=?^_`{|}~-]+@[a-z0-9.-]+\\.[a-z]{2,}"; "[email]")
    | gsub("(?<![0-9A-Za-z_])eyJ[A-Za-z0-9_-]{8,}\\.[A-Za-z0-9_-]+\\.[A-Za-z0-9_-]*"; "[jwt]")
    | gsub("(?<![0-9A-Za-z_])(sntry[us]_|ghp_|gho_|github_pat_|sk-)[A-Za-z0-9_-]{8,}"; "[segredo]")
    | gsub("(?<k>(?i:bearer|token|authorization))[=: ]+[A-Za-z0-9._~+/\u017f\u212a-]{12,}"; "\(.k)=[segredo]")
    | gsub("(?<![0-9A-Za-z_])[0-9]{2}\\.?[0-9]{3}\\.?[0-9]{3}/?[0-9]{4}-?[0-9]{2}(?![0-9A-Za-z_])"; "[cnpj]")
    | gsub("(?:(?<![0-9A-Za-z_])(?=[0-9A-Za-z_])|(?<=[0-9A-Za-z_])(?![0-9A-Za-z_]))(?i:[a-z0-9]{2}\\.[a-z0-9]{3}\\.[a-z0-9]{3}/[a-z0-9]{4}-[0-9]{2}|[a-z0-9]{12}[0-9]{2})(?![0-9A-Za-z_])"; "[cnpj]")
    | gsub("(?<![0-9A-Za-z_])[0-9]{3}\\.?[0-9]{3}\\.?[0-9]{3}-?[0-9]{2}(?![0-9A-Za-z_])"; "[cpf]")
    | gsub("(?<![0-9A-Za-z_])[0-9]{1,3}\\.[0-9]{1,3}\\.[0-9]{1,3}\\.[0-9]{1,3}(?![0-9A-Za-z_])"; "[ip]")
    | gsub("\\+55[ -]?\\(?[0-9]{2}\\)?[ -]?[0-9]{4,5}-?[0-9]{4}(?![0-9])"; "[telefone]")
    | gsub("\\([0-9]{2}\\)[ -]?[0-9]{4,5}-?[0-9]{4}(?![0-9])"; "[telefone]")
    | gsub("(?<![0-9])[0-9]{2} [0-9]{4,5}-[0-9]{4}(?![0-9])"; "[telefone]")
    | gsub("(?<![0-9A-Za-z_])(?:[0-9A-Fa-f]{1,4}:){3,7}[0-9A-Fa-f]{1,4}(?![0-9A-Za-z_])"; "[ip]")
    | gsub("(?<![0-9A-Za-z:])(?![0-9]{1,2}(:[0-9]{1,2}){1,3}(?![0-9A-Za-z:]))(?=[0-9A-Fa-f:]*[0-9])(?:[0-9A-Fa-f]{0,4}:){2,8}[0-9A-Fa-f]{0,4}(?![0-9A-Za-z])"; "[ip]")
    | gsub("[\u017f\u212a](?i:[a-z0-9]\\.[a-z0-9]{3}\\.[a-z0-9]{3}/[a-z0-9]{4}-[0-9]{2}|[a-z0-9]{11}[0-9]{2})(?![0-9A-Za-z_])"; "[cnpj]")
  else . end;
# seguro: limpar + neutraliza menções (@), referências (#123) e quebras de linha
def seguro:
  if type == "string" then
    limpar
    | gsub("[\\r\\n]+"; " ")
    | gsub("@"; "@​")
    | gsub("#(?=[0-9])"; "# ")
  else . end;
JQ

# --- dados de entrada -----------------------------------------------------
LISTA="$(sentry_get "/organizations/$ORG/issues/?query=is%3Aunresolved&sort=date&limit=100&statsPeriod=14d")" || { log "falha de rede/API ao listar problemas do Sentry; tente de novo no próximo ciclo"; exit 0; }
if ! printf '%s' "$LISTA" | jq -e 'type=="array"' >/dev/null 2>&1; then
  log "resposta inesperada do Sentry (não é lista); abortando sem erro"; exit 0
fi
# a listagem tem limite de 100: se veio cheia, pode haver problemas além desta página
[ "$(printf '%s' "$LISTA" | jq 'length')" -ge 100 ] && log "AVISO: lista do Sentry no limite de 100 problemas; há problemas além desta página, que não foram vistos"

if [ -n "$FIX" ]; then
  GH="$(cat "$FIX/gh-issues.json" 2>/dev/null || echo '[]')"
else
  GH="$(gh issue list -R "$REPO" --label sentry --state all --limit 1000 --json number,state,closedAt,body 2>>"$LOG")" || { log "falha ao listar issues do GitHub; tente de novo no próximo ciclo"; exit 0; }
fi
GH_N="$(printf '%s' "$GH" | jq 'length' 2>/dev/null || echo 0)"
[ "$GH_N" -ge 1000 ] && log "AVISO: lista de issues do GitHub no limite de 1000; issues além dela não foram conferidas"
ESTADO_JSON='{"comentados":{}}'
if [ -r "$ESTADO" ]; then
  if ESTADO_LIDO="$(jq -c 'if type=="object" then . else error("não é objeto") end' "$ESTADO" 2>/dev/null)"; then
    ESTADO_JSON="$ESTADO_LIDO"
  else
    log "estado inválido em $ESTADO; começando do zero"; ESTADO_JSON='{}'
  fi
fi
IGN='[]'; [ -r "$IGNORAR" ] && IGN="$(jq '.regras // []' "$IGNORAR")"

criadas=0; reabertas=0; ignoradas=0; existentes=0; adiadas=0
NOVO_ESTADO="$ESTADO_JSON"

# gh_num <shortId> -> "numero estado closedAt" da issue com o marcador
gh_achar() { printf '%s' "$GH" | jq -r --arg m "sentry-id: $1" \
  '[.[] | select((.body // "") | split("\n") | any(. == $m))] | sort_by(.number) | last // empty | "\(.number) \(.state) \(.closedAt // "")"'; }

corpo_issue() { # $1 = issue Sentry (json), $2 = evento (json)
  jq -r -n --argjson i "$1" --argjson e "$2" --arg host "$HOST" "$JQ_LIMPAR"'
    def tag($k): ([($e.tags // [])[] | select(.key==$k) | .value] | first) // null;
    def amb: (tag("environment") // "desconhecido") | seguro;
    def rel: ((($e.release // {}).version // tag("release")) // "desconhecida") | seguro;
    def frames: [($e.entries // [])[] | select(.type=="exception") | .data.values[]? | .stacktrace.frames[]?]
      | map(select(.inApp == true)) as $app
      | (if ($app|length) > 0 then $app else [] end) | reverse | .[0:5]
      | map("- `\((.filename // .module // "?") | seguro):\(.lineNo // "?")` em `\((.function // "?") | seguro)`");
    "sentry-id: \($i.shortId)\n\n"
    + "## Problema no Sentry\n\n"
    + "- **Título:** \(($i.title // "") | seguro)\n"
    + "- **Origem (culprit):** \(($i.culprit // "") | seguro)\n"
    + "- **Projeto:** \((($i.project.slug // "?") | seguro))\n"
    + "- **Nível:** \($i.level // "?")\n"
    + "- **Primeira ocorrência:** \($i.firstSeen // "?")\n"
    + "- **Última ocorrência:** \($i.lastSeen // "?")\n"
    + "- **Eventos:** \($i.count // "?")\n"
    + "- **Usuários afetados:** \($i.userCount // 0)\n"
    + "- **Ambiente:** \(amb)\n"
    + "- **Release:** \(rel)\n"
    + "- **Link:** \($i.permalink // ("https://" + $host))\n"
    + (if (frames|length) > 0 then "\n## Trechos principais da pilha\n\n" + (frames | join("\n")) + "\n" else "" end)
    + "\n---\nIssue criada pela sincronia local (`scripts/sentry-issues.sh`). Fluxo: issue → teste que reproduz → correção → CI → `Fixes \($i.shortId)`. Dados pessoais são removidos automaticamente; confira o link do Sentry para o contexto completo.\n"'
}

while IFS= read -r ISSUE; do
  [ -z "$ISSUE" ] && continue
  SID="$(jq -r '.shortId' <<<"$ISSUE")"
  # ruído conhecido
  motivo="$(jq -r --argjson r "$IGN" '
    . as $i | [$r[] | . as $g | select(
      ($g.titulo == null or (($i.title // "") | test($g.titulo))) and
      ($g.culprit == null or (($i.culprit // "") | test($g.culprit))) and
      ($g.mensagem == null or ((($i.metadata.value // "") + " " + ($i.title // "")) | test($g.mensagem)))
    )] | first | .motivo // empty' <<<"$ISSUE")"
  if [ -n "$motivo" ]; then
    ignoradas=$((ignoradas+1)); saida "IGNORAR $SID ($motivo)"; continue
  fi

  ACHOU="$(gh_achar "$SID")"
  LASTSEEN="$(jq -r '.lastSeen // ""' <<<"$ISSUE")"
  TITULO="$(jq -r --arg t "[Sentry] " "$JQ_LIMPAR"' $t + .shortId + ": " + ((.title // "sem título") | seguro | .[0:120])' <<<"$ISSUE")"

  if [ -z "$ACHOU" ]; then
    if [ "$criadas" -ge "$MAX_CRIAR" ]; then adiadas=$((adiadas+1)); continue; fi
    ID="$(jq -r '.id' <<<"$ISSUE")"
    EVENTO="$(sentry_get "/organizations/$ORG/issues/$ID/events/latest/" 2>/dev/null)" || EVENTO='{}'
    [ -z "$EVENTO" ] && EVENTO='{}'
    CORPO="$(corpo_issue "$ISSUE" "$EVENTO")"
    saida "CRIAR $SID: $TITULO"
    if [ "$SIMULAR" = 1 ]; then
      saida "--- corpo ---"; saida "$CORPO"; saida "-------------"
    else
      gh issue create -R "$REPO" --label sentry --label bug --title "$TITULO" --body "$CORPO" >/dev/null 2>>"$LOG" \
        || { log "falha ao criar issue de $SID; seguirá no próximo ciclo"; continue; }
      sleep 1
    fi
    criadas=$((criadas+1)); continue
  fi

  read -r NUM ESTADO_GH FECHADA <<<"$ACHOU"
  existentes=$((existentes+1))
  if [ "$ESTADO_GH" = "CLOSED" ] || [ "$ESTADO_GH" = "closed" ]; then
    REGREDIU="$(jq -r --arg f "$FECHADA" '(.substatus == "regressed") or ($f != "" and (.lastSeen // "") > $f)' <<<"$ISSUE")"
    JA="$(jq -r --arg s "$SID" '.comentados[$s] // ""' <<<"$NOVO_ESTADO")"
    if [ "$REGREDIU" = "true" ] && [ "$JA" != "$LASTSEEN" ]; then
      saida "REABRIR #$NUM ($SID voltou em $LASTSEEN)"
      if [ "$SIMULAR" != 1 ]; then
        MSG="O Sentry registrou o problema **$SID** de novo (última ocorrência: $LASTSEEN; eventos: $(jq -r '.count' <<<"$ISSUE"); usuários: $(jq -r '.userCount // 0' <<<"$ISSUE")). Reabrindo para investigar a regressão. $(jq -r '.permalink // ""' <<<"$ISSUE")"
        gh issue reopen "$NUM" -R "$REPO" >/dev/null 2>>"$LOG" && gh issue comment "$NUM" -R "$REPO" --body "$MSG" >/dev/null 2>>"$LOG" \
          && NOVO_ESTADO="$(jq --arg s "$SID" --arg v "$LASTSEEN" '.comentados[$s]=$v' <<<"$NOVO_ESTADO")" \
          || log "falha ao reabrir #$NUM"
        sleep 1
      fi
      reabertas=$((reabertas+1))
    fi
  fi
done < <(printf '%s' "$LISTA" | jq -c '.[]')

if [ "$SIMULAR" != 1 ]; then
  TMP_ESTADO="$(mktemp "$CACHE/sentry-issues-estado.XXXXXX")"
  if printf '%s\n' "$NOVO_ESTADO" | jq --arg t "$(date -Is)" '.ultima_execucao=$t' >"$TMP_ESTADO" 2>>"$LOG"; then
    mv "$TMP_ESTADO" "$ESTADO"
  else
    rm -f "$TMP_ESTADO"; log "falha ao gravar o estado; o próximo ciclo refaz a conferência"
  fi
fi
log "sincronia concluída: criar=$criadas reabrir=$reabertas ignoradas=$ignoradas já_existentes=$existentes adiadas=$adiadas$([ "$SIMULAR" = 1 ] && echo ' (simulação)')"
exit 0
