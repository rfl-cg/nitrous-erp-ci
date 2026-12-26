#!/usr/bin/env bash
# Verificações da API além da suíte (X-26). Rodam na imagem de teste (deploy/test-go.Dockerfile), como o
# scripts/test-api.sh; com CI=1 ou sem Docker, usam o Go da máquina. As ferramentas vêm por `go run pkg@versão`,
# com versão fixa (nada para instalar; o módulo fica no volume nitrous-gomod).
# Uso:
#   bash scripts/go-checks.sh              # estáticas: gofmt -l, go build, go vet, staticcheck, govulncheck (sem banco)
#   bash scripts/go-checks.sh fuzz         # TEST-07: rodada curta (FUZZTIME, padrão 10s por alvo) dos fuzz dos leitores de arquivo de dinheiro (sem banco)
#   bash scripts/go-checks.sh race         # go test -race só nos pacotes fiscais (usa o banco NITROUS_TEST_DB)
#   bash scripts/go-checks.sh morto        # QUAL-02: funções inalcançáveis (deadcode -test), menos api/deadcode-excecoes.txt; imprime só as linhas
#   bash scripts/go-checks.sh cobertura F  # resumo informativo da cobertura por pacote, a partir do perfil F (em api/)
# GO_CHECKS_PULAR_VULN=1 pula o govulncheck (ele consulta vuln.go.dev; sem rede, falha).
# A configuração do staticcheck fica em api/staticcheck.conf.
set -euo pipefail
raiz="$(cd "$(dirname "$0")/.." && pwd)"

STATICCHECK=honnef.co/go/tools/cmd/staticcheck@v0.8.2
GOVULNCHECK=golang.org/x/vuln/cmd/govulncheck@v1.10.0
PACOTES_RACE=./internal/fiscal/...
# Alvos de fuzz dos leitores de dinheiro (TEST-07): pacote:alvo. Cada um roda FUZZTIME (padrão 10s); falha deixa o corpus em testdata/fuzz.
ALVOS_FUZZ="financeiro/ofx:FuzzParse financeiro/cnab:FuzzLerRetorno financeiro/cnab:FuzzLerCodigo platform/pix:FuzzCampos platform/pix:FuzzNormalizarChave condicoes:FuzzGerar condicoes:FuzzDescontoDe"
DEADCODE=golang.org/x/tools/cmd/deadcode@v0.53.0

# roda: executa um script bash em api/, na imagem de teste ou no Go da máquina.
roda() {
  if [ -n "${CI:-}" ] || ! command -v docker >/dev/null; then
    (cd "$raiz/api" && bash -c "$1")
  else
    local imagem="nitrous-test-go:1.27"
    docker image inspect "$imagem" >/dev/null 2>&1 || docker build -t "$imagem" -f "$raiz/deploy/test-go.Dockerfile" "$raiz/deploy"
    MSYS_NO_PATHCONV=1 docker run --rm -v "$raiz/api:/src" -w /src -v nitrous-gomod:/go/pkg/mod -v nitrous-gocache:/root/.cache/go-build \
      "$imagem" bash -c "$1"
  fi
}

case "${1:-estaticas}" in
  estaticas)
    vuln='echo "--- govulncheck ($GOVULNCHECK)"; go run '"$GOVULNCHECK"' ./...'
    [ -n "${GO_CHECKS_PULAR_VULN:-}" ] && vuln='echo "--- govulncheck: pulado (GO_CHECKS_PULAR_VULN)"'
    roda "set -euo pipefail
      GOVULNCHECK=$GOVULNCHECK
      echo '--- gofmt -l'
      fora=\$(gofmt -l .)
      if [ -n \"\$fora\" ]; then echo \"\$fora\"; echo 'Rode gofmt -w nos arquivos acima.'; exit 1; fi
      echo '--- go build e go vet'
      go build ./...
      go vet ./...
      echo '--- staticcheck ($STATICCHECK; configuração em api/staticcheck.conf)'
      go run $STATICCHECK ./...
      $vuln
      echo '--- verificações estáticas OK'"
    ;;
  race)
    # O race detector precisa de cgo (a imagem golang já traz o gcc). Parte dos testes fiscais usa o banco.
    bash "$raiz/scripts/test-api.sh" -race -timeout 60m $PACOTES_RACE
    ;;
  morto)
    # Testes contam como raiz (-test): só aparece o que nem o código nem os testes chamam. Rotas Huma e ferramentas MCP
    # são fechamentos registrados em tempo de execução e já saem alcançáveis. Exceções (motivo em cada linha): api/deadcode-excecoes.txt.
    roda "set -o pipefail; go run $DEADCODE -test ./... | { grep -v -E -f <(grep -v -E '^(#|\$)' deadcode-excecoes.txt) || true; }"
    ;;
  fuzz)
    tempo="${FUZZTIME:-10s}"
    roda "set -euo pipefail
      for a in $ALVOS_FUZZ; do
        pkg=\${a%%:*}; alvo=\${a##*:}
        echo \"--- fuzz \$alvo (\$pkg, $tempo)\"
        go test ./internal/\$pkg -run '^\$' -fuzz=\"^\$alvo\\\$\" -fuzztime=$tempo -parallel 2
      done
      echo '--- fuzz OK'"
    ;;
  cobertura)
    perfil="$raiz/api/${2:?informe o perfil de cobertura (caminho relativo a api/)}"
    [ -f "$perfil" ] || { echo "perfil de cobertura não encontrado: $perfil"; exit 1; }
    # Linhas do perfil: arquivo.go:ini.col,fim.col instruções contagem. Soma instruções por pacote (diretório).
    awk -F'[: ]' 'NR > 1 && NF >= 4 {
        n = split($1, p, "/"); pkg = p[1]; for (i = 2; i < n; i++) pkg = pkg "/" p[i]
        sub(/^nitrous\/api\//, "", pkg)
        tot[pkg] += $(NF-1); if ($NF > 0) cob[pkg] += $(NF-1); T += $(NF-1); if ($NF > 0) C += $(NF-1)
      }
      END {
        for (k in tot) printf "%6.1f%%  %s\n", (tot[k] ? 100 * cob[k] / tot[k] : 0), k | "sort -k2"
        close("sort -k2")
        printf "%6.1f%%  TOTAL (informativo; não reprova)\n", (T ? 100 * C / T : 0)
      }' "$perfil"
    ;;
  *)
    echo "uso: bash scripts/go-checks.sh [estaticas|race|fuzz|morto|cobertura PERFIL]"; exit 2
    ;;
esac
