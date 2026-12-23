#!/usr/bin/env bash
# TEST-05: detector de teste instável. Roda só o que é NOVO ou ALTERADO contra a base (origin/main), repetido e em ordem aleatória,
# e diz «estável» ou «instável (n de m)» por teste. Reaproveita scripts/test-api.sh (Go, Docker, NITROUS_TEST_DB) e o Playwright
# (--repeat-each, --retries=0, projetos do e2e/playwright.config.ts). Tudo passa pelo vaga-teste (limite de testes pesados da máquina).
#   bash scripts/estabilidade.sh [--seco] [--go|--e2e] [--base REF] [--go-n 5] [--e2e-n 3]
#   --seco              só imprime o que rodaria (alvos e comandos); não toca em banco, Docker nem navegador
#   --alvos-go ARQ      usa os alvos do arquivo (linhas «diretório_do_pacote<TAB>TestA|TestB») em vez de descobrir pelo git
#   --classificar ARQ   lê a saída de `go test -v` de ARQ e imprime os veredictos (usado no autoteste)
# Variáveis: NITROUS_TEST_DB (padrão nitrous_test_estab; criado se faltar), ESTAB_VAGA (padrão vaga-teste; vazio = sem vaga),
#   ESTAB_GO_CMD (padrão «bash scripts/test-api.sh»), ESTAB_E2E_PROJETOS (padrão «desktop celular»),
#   ESTAB_QUARENTENA (padrão scripts/quarentena.txt), ESTABILIDADE_AVISO=1 (nunca reprova; é como a ci-local.sh chama).
#   O E2E precisa da pilha no ar: E2E_WEB_URL e E2E_API_URL (veja docs/ORQUESTRACAO.md); sem elas o E2E é pulado com aviso.
# O Playwright não embaralha a ordem dos testes; no E2E a repetição (--repeat-each) é o detector. No Go, -shuffle=on.
#   ESTAB_MAX_TESTES (padrão 40: acima disso o passo é pulado com aviso, para não prender vaga por horas), ESTAB_TIMEOUT (go test -timeout, padrão 30m).
#   Perfis de toque: só `celular` por padrão (um de computador e um de toque); troque com ESTAB_E2E_PROJETOS="desktop tablet-retrato" etc.
#   Requer bash 4 ou mais (arrays associativos).
# Saída: 0 tudo estável; 1 instável ou sem resultado (0 com ESTABILIDADE_AVISO=1); 2 uso errado ou quarentena inválida.
set -euo pipefail
[ "${BASH_VERSINFO[0]}" -ge 4 ] || { echo "estabilidade: precisa de bash 4 ou mais" >&2; exit 2; }
raiz="$(cd "$(dirname "$0")/.." && pwd)"
cd "$raiz"

seco="" base="origin/main" go_n=5 e2e_n=3 so="" alvos_go="" classificar=""
while [ $# -gt 0 ]; do
  case "$1" in
    --seco) seco=1 ;;
    --go) so=go ;;
    --e2e) so=e2e ;;
    --base) base="$2"; shift ;;
    --go-n) go_n="$2"; shift ;;
    --e2e-n) e2e_n="$2"; shift ;;
    --alvos-go) alvos_go="$2"; shift ;;
    --classificar) classificar="$2"; shift ;;
    *) echo "uso: scripts/estabilidade.sh [--seco] [--go|--e2e] [--base REF] [--go-n N] [--e2e-n N]" >&2; exit 2 ;;
  esac
  shift
done

aviso="${ESTABILIDADE_AVISO:-}"
vaga="${ESTAB_VAGA-vaga-teste}"
if [ -n "$vaga" ] && ! command -v "$vaga" >/dev/null 2>&1; then
  if [ -x "$HOME/.local/bin/$vaga" ]; then vaga="$HOME/.local/bin/$vaga"
  else echo "estabilidade: $vaga não encontrado; rodando sem vaga" >&2; vaga=""; fi
fi
if [ -n "${NITROUS_TEST_DB:-}" ]; then db="$NITROUS_TEST_DB"; db_nosso=""
else  # banco próprio derivado do branch, apagado no fim (só o que o script criou)
  slug="$(git rev-parse --abbrev-ref HEAD 2>/dev/null | tr -c 'a-zA-Z0-9\n' '_' | tr 'A-Z' 'a-z' | cut -c1-24)"
  db="nitrous_test_estab_${slug:-padrao}"; db_nosso=1
fi
max_testes="${ESTAB_MAX_TESTES:-40}"
go_timeout="${ESTAB_TIMEOUT:-30m}"
go_cmd="${ESTAB_GO_CMD:-bash scripts/test-api.sh}"
quarentena="${ESTAB_QUARENTENA:-scripts/quarentena.txt}"

# Quarentena: cada linha útil tem «nome | motivo | id», os três preenchidos.
declare -A em_quarentena=()
validar_quarentena() {
  local n=0 linha nome motivo id
  [ -f "$quarentena" ] || return 0
  while IFS= read -r linha || [ -n "$linha" ]; do
    n=$((n + 1))
    case "$linha" in ''|\#*) continue ;; esac
    IFS='|' read -r nome motivo id <<<"$linha"
    nome="$(echo "$nome" | xargs)"; motivo="$(echo "${motivo:-}" | xargs)"; id="$(echo "${id:-}" | xargs)"
    if [ -z "$nome" ] || [ -z "$motivo" ] || [ -z "$id" ]; then
      echo "estabilidade: $quarentena:$n sem nome, motivo ou ID do item que conserta: $linha" >&2; return 1
    fi
    em_quarentena["$nome"]="$motivo ($id)"
  done <"$quarentena"
}

# Lê `go test -v` (stdin) e imprime «STATUS<TAB>teste<TAB>falhas<TAB>execuções» por teste de nível superior.
classificar_go() {
  awk '/^--- (PASS|FAIL): Test/ { n = $3; tot[n]++; if ($2 == "FAIL:") f[n]++; if (!(n in ord)) { ord[n] = ++k; nome[k] = n } }
       END { for (i = 1; i <= k; i++) { n = nome[i]; printf "%s\t%s\t%d\t%d\n", (f[n] > 0 ? "instavel" : "estavel"), n, f[n], tot[n] } }'
}

if [ -n "$classificar" ]; then classificar_go <"$classificar"; exit 0; fi

validar_quarentena || exit 2
limpar_banco() {
  if [ -n "${estab_banco_criado:-}" ] && [ -n "$db_nosso" ]; then
    docker exec -i nitrous-dev-postgres-1 psql -U nitrous -d postgres -q -c "DROP DATABASE IF EXISTS $db WITH (FORCE)" >/dev/null 2>&1 || true
  fi
}
trap limpar_banco EXIT
validar_base() {
  git rev-parse --verify --quiet "$base^{commit}" >/dev/null || { echo "estabilidade: --base '$base' não existe (git fetch origin?)" >&2; exit 2; }
}
instaveis=0
relatorio() {  # relatorio STATUS nome falhas total
  local st="$1" nome="$2" f="$3" t="$4" q=""
  # quarentena vale pelo nome inteiro ou, no E2E, pelo arquivo do spec
  q="${em_quarentena[$nome]:-${em_quarentena[${nome%% ›*}]:-}}"
  if [ "$st" = estavel ]; then echo "  estável    $nome ($t de $t)"
  elif [ -n "$q" ]; then echo "  quarentena $nome: instável ($f de $t), em quarentena: $q"
  else echo "  instável   $nome ($f de $t)"; instaveis=$((instaveis + 1)); fi
}

garantir_banco() {
  [ -n "${estab_banco_ok:-}" ] && return 0
  [ -n "${ESTAB_PULAR_BANCO:-}" ] && return 0
  local psql="docker exec -i nitrous-dev-postgres-1 psql -U nitrous -d postgres -q -t -A"
  if [ "$($psql -c "SELECT 1 FROM pg_database WHERE datname='$db'")" != 1 ]; then $psql -c "CREATE DATABASE $db" >/dev/null; estab_banco_criado=1; fi
  estab_banco_ok=1
}

# ---- Go: testes novos ou alterados -------------------------------------------------------------------------------------------------
descobrir_go() {  # imprime «diretório<TAB>TestA|TestB» (diretório relativo a api/)
  local ref arq linhas nomes
  ref="$(git merge-base "$base" HEAD 2>/dev/null || echo "$base")"
  { git diff --name-only --diff-filter=ACMR "$ref" -- 'api/*_test.go'; git ls-files -o --exclude-standard -- 'api/*_test.go'; } | sort -u | while IFS= read -r arq; do
    [ -f "$arq" ] || continue
    if git cat-file -e "$ref:$arq" 2>/dev/null; then
      linhas="$(git diff -U0 "$ref" -- "$arq" | sed -n 's/^@@ .* +\([0-9]*\),\{0,1\}\([0-9]*\) @@.*/\1 \2/p')"
    else linhas="1 999999"; fi   # arquivo novo: todos os testes
    # Teste = bloco de «func TestX(» até o próximo «func»; entra se alguma linha alterada cair nele. Se só um helper mudou, o arquivo todo.
    nomes="$(awk -v hunks="$linhas" '
      BEGIN { n = split(hunks, h, "\n"); for (i = 1; i <= n; i++) { split(h[i], p, " "); a[i] = p[1]; b[i] = (p[2] == "" ? 1 : p[2]); if (b[i] == 0) b[i] = 1 } }
      function toca(ini, fim,   i) { for (i = 1; i <= n; i++) if (a[i] <= fim && a[i] + b[i] - 1 >= ini) return 1; return 0 }
      function fecha(fim) { if (nome != "") { todos[++t] = nome; ri[t] = ini; rf[t] = fim; if (toca(ini, fim)) sel[++s] = nome }; nome = "" }
      # alteração fora de qualquer Test (helper, variável, import) vale para o arquivo todo
      function fora(   i, j, d) { for (i = 1; i <= n; i++) { d = 0; for (j = 1; j <= t; j++) if (a[i] >= ri[j] && a[i] + b[i] - 1 <= rf[j]) d = 1; if (!d) return 1 } return 0 }
      /^func / { fecha(NR - 1); if ($0 ~ /^func Test[A-Za-z0-9_]*\(t \*testing\.T\)/) { nome = substr($0, 6); sub(/\(.*/, "", nome); ini = NR } }
      END { fecha(NR); if (fora()) { for (i = 1; i <= t; i++) printf "%s%s", (i > 1 ? "|" : ""), todos[i] } else for (i = 1; i <= s; i++) printf "%s%s", (i > 1 ? "|" : ""), sel[i] }' "$arq")"
    [ -n "$nomes" ] || continue
    printf '%s\t%s\n' "$(dirname "${arq#api/}")" "$nomes"
  done
}

rodar_go() {
  local alvos total dir nomes saida st nome f t achou="" cmd
  if [ -n "$alvos_go" ]; then alvos="$(cat "$alvos_go")"; else validar_base; alvos="$(descobrir_go)"; fi
  echo "== Go: testes novos ou alterados contra $base (-shuffle=on -count=$go_n, banco $db)"
  [ -n "$alvos" ] || { echo "  nenhum teste Go novo ou alterado"; return 0; }
  total="$(tr -cd '|\n' <<<"$alvos" | wc -c)"; total=$((total + 0))
  if [ "$total" -gt "$max_testes" ]; then
    echo "  AVISO: cerca de $total testes Go para repetir, acima de ESTAB_MAX_TESTES=$max_testes; passo Go pulado (suba o limite ou use --base mais perto)"; return 0
  fi
  while IFS=$'\t' read -r dir nomes; do
    [ -n "$dir" ] || continue
    achou=1
    cmd="NITROUS_TEST_DB=$db ${vaga:+$vaga }$go_cmd -v -shuffle=on -count=$go_n -timeout=$go_timeout -run '^($nomes)\$' ./$dir/"
    echo "  \$ $cmd"
    [ -n "$seco" ] && continue
    garantir_banco
    saida="$(mktemp)"
    # shellcheck disable=SC2086  # vaga e go_cmd são comandos com argumentos
    NITROUS_TEST_DB="$db" $vaga $go_cmd -v -shuffle=on -count="$go_n" -timeout="$go_timeout" -run "^($nomes)\$" "./$dir/" >"$saida" 2>&1 || true
    if ! grep -q '^--- \(PASS\|FAIL\): Test' "$saida"; then
      echo "  sem resultado em ./$dir/ (falha de compilação ou de preparo); últimas linhas:"; tail -n 15 "$saida" | sed 's/^/    /'
      instaveis=$((instaveis + 1))
    else
      while IFS=$'\t' read -r st nome f t; do relatorio "$st" "$nome" "$f" "$t"; done < <(classificar_go <"$saida")
    fi
    rm -f "$saida"
  done <<<"$alvos"
  [ -n "$achou" ] || echo "  nenhum teste Go novo ou alterado"
}

# ---- E2E: specs novos ou alterados --------------------------------------------------------------------------------------------------
LEITOR_E2E='
const r = JSON.parse(require("fs").readFileSync(process.argv[1], "utf8")), m = new Map();
const visita = (s, arq) => {
  for (const x of s.specs || []) for (const t of x.tests || []) {
    const k = (s.file || arq) + " › " + x.title, a = m.get(k) || [0, 0];
    for (const res of t.results || []) { a[1]++; if (res.status !== "passed" && res.status !== "skipped") a[0]++; }
    m.set(k, a);
  }
  for (const c of s.suites || []) visita(c, s.file || arq);
};
for (const s of r.suites || []) visita(s, s.file);
for (const [k, [f, t]] of m) console.log([f > 0 ? "instavel" : "estavel", k, f, t].join("\t"));'

rodar_e2e() {
  local ref specs helpers h b afetados arqs=() p a sel json args
  ref="$(git merge-base "$base" HEAD 2>/dev/null || echo "$base")"
  specs="$({ git diff --name-only --diff-filter=ACMR "$ref" -- 'e2e/tests/*.spec.ts'; git ls-files -o --exclude-standard -- 'e2e/tests/*.spec.ts'; } | sort -u)"
  validar_base
  # helper compartilhado alterado: roda os specs que o importam (e avisa)
  helpers="$(git diff --name-only --diff-filter=ACMR "$ref" -- 'e2e/tests/helpers/*' 'e2e/fixtures/*' 'e2e/rede-retry.ts'; git ls-files -o --exclude-standard -- 'e2e/tests/helpers/*')"
  if [ -n "$helpers" ]; then
    while IFS= read -r h; do
      [ -n "$h" ] || continue
      b="$(basename "${h%.*}")"
      afetados="$(grep -l "[/\"']$b[\"']" e2e/tests/*.spec.ts 2>/dev/null || true)"
      echo "  AVISO: helper alterado ($h): specs que o importam entram na rodada: $(echo "$afetados" | xargs -n1 basename 2>/dev/null | tr '\n' ' ')"
      specs="$(printf '%s\n%s\n' "$specs" "$afetados" | sed '/^$/d' | sort -u)"
    done <<<"$helpers"
  fi
  echo "== E2E: specs novos ou alterados contra $base (--repeat-each=$e2e_n --retries=0)"
  [ -n "$specs" ] || { echo "  nenhum spec E2E novo ou alterado"; return 0; }
  while IFS= read -r p; do arqs+=("${p#e2e/}"); done <<<"$specs"
  if [ "${#arqs[@]}" -gt "$max_testes" ]; then
    echo "  AVISO: ${#arqs[@]} specs para repetir, acima de ESTAB_MAX_TESTES=$max_testes; passo E2E pulado"; return 0
  fi
  for p in ${ESTAB_E2E_PROJETOS:-desktop celular}; do
    sel=()
    # Mantenha os perfis de toque em sincronia com playwright.config.ts e check-specs-helpers.mjs.
    for a in "${arqs[@]}"; do
      if [ "$p" = desktop ] || [[ "$a" =~ (^|/)(mobile-[^/]*|painel|fiscal-homologacao|acesso-grupos-matriz|acesso-confirmacao|acesso-campos|acesso-sessoes|acesso-limite-aprovacao|acesso-simulador|acesso-ia-perfil|grupos-ia-cf12)\.spec\.ts$ ]]; then sel+=("$a"); fi
    done
    [ ${#sel[@]} -gt 0 ] || continue
    json="$(mktemp)"
    args="--project=$p --repeat-each=$e2e_n --retries=0 --workers=${ESTAB_E2E_WORKERS:-1} --reporter=json ${sel[*]}"
    echo "  \$ (cd e2e && PLAYWRIGHT_JSON_OUTPUT_NAME=<json> ${vaga:+$vaga }npx playwright test $args)"
    if [ -n "$seco" ]; then rm -f "$json"; continue; fi
    if [ -z "${E2E_WEB_URL:-}" ] || [ -z "${E2E_API_URL:-}" ]; then
      echo "  pulado: defina E2E_WEB_URL e E2E_API_URL (pilha própria no ar; veja docs/ORQUESTRACAO.md)"; rm -f "$json"; continue
    fi
    # shellcheck disable=SC2086  # vaga e args são comandos com argumentos
    (cd e2e && PLAYWRIGHT_JSON_OUTPUT_NAME="$json" $vaga npx playwright test $args >/dev/null 2>&1) || true
    echo "  perfil $p:"
    if [ -s "$json" ]; then
      while IFS=$'\t' read -r st nome f t; do relatorio "$st" "$nome" "$f" "$t"; done < <(node -e "$LEITOR_E2E" "$json")
    else echo "  sem resultado do Playwright no perfil $p"; instaveis=$((instaveis + 1)); fi
    rm -f "$json"
  done
}

[ "$so" != e2e ] && rodar_go
[ "$so" != go ] && rodar_e2e
echo
if [ "$instaveis" -gt 0 ]; then
  echo "estabilidade: $instaveis teste(s) instável(is) ou sem resultado"
  [ -n "$aviso" ] && { echo "(modo aviso: não reprova)"; exit 0; }
  exit 1
fi
echo "estabilidade: tudo estável"
