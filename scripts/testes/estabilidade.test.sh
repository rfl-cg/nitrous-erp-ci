#!/usr/bin/env bash
# Autoteste do scripts/estabilidade.sh (TEST-05), sem banco, Docker nem navegador: usa um módulo Go descartável em diretório temporário.
# Uso: bash scripts/testes/estabilidade.test.sh   (precisa só de go e bash)
set -euo pipefail
raiz="$(cd "$(dirname "$0")/../.." && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/mod/pkg"
cat >"$tmp/mod/go.mod" <<'EOF'
module fixture

go 1.21
EOF
cat >"$tmp/mod/pkg/f_test.go" <<'EOF'
package pkg

import "testing"

var execucoes int

// Falha só na 3ª execução de 5: o que um teste instável faz de vez em quando.
func TestDeBrincadeira(t *testing.T) {
	execucoes++
	if execucoes == 3 {
		t.Fatal("falha intermitente")
	}
}

func TestEstavel(t *testing.T) {}
EOF
cat >"$tmp/go.sh" <<EOF
#!/usr/bin/env bash
cd "$tmp/mod" && exec go test "\$@"
EOF
printf 'pkg\tTestDeBrincadeira|TestEstavel\n' >"$tmp/alvos"
roda() { ESTAB_VAGA="" ESTAB_GO_CMD="bash $tmp/go.sh" ESTAB_PULAR_BANCO=1 ESTAB_QUARENTENA="${Q:-$tmp/nao-existe}" bash "$raiz/scripts/estabilidade.sh" --go --alvos-go "$tmp/alvos" "$@"; }
falhou=0
confere() { if ! eval "$2"; then echo "FALHOU: $1"; falhou=1; else echo "ok: $1"; fi; }

saida="$(roda 2>&1)" && cod=0 || cod=$?
confere "teste que falha 1 vez em 5 reprova (exit 1)" "[ $cod -eq 1 ]"
confere "relatório diz «instável (1 de 5)»" "grep -q 'instável   TestDeBrincadeira (1 de 5)' <<<\"\$saida\""
confere "teste estável aprovado" "grep -q 'estável    TestEstavel (5 de 5)' <<<\"\$saida\""

saida="$(ESTABILIDADE_AVISO=1 roda 2>&1)" && cod=0 || cod=$?
confere "modo aviso não reprova (exit 0)" "[ $cod -eq 0 ]"

printf 'TestDeBrincadeira | espera cega no relógio | TEST-03\n' >"$tmp/q-ok.txt"
saida="$(Q="$tmp/q-ok.txt" roda 2>&1)" && cod=0 || cod=$?
confere "quarentena justificada não reprova" "[ $cod -eq 0 ] && grep -q 'quarentena TestDeBrincadeira' <<<\"\$saida\""

printf 'TestDeBrincadeira | sem id |\n' >"$tmp/q-ruim.txt"
saida="$(Q="$tmp/q-ruim.txt" roda 2>&1)" && cod=0 || cod=$?
confere "quarentena sem ID do conserto reprova (exit 2)" "[ $cod -eq 2 ]"

# Deixa só o teste estável: tudo estável, exit 0.
printf 'pkg\tTestEstavel\n' >"$tmp/alvos"
saida="$(roda 2>&1)" && cod=0 || cod=$?
confere "só estáveis: exit 0" "[ $cod -eq 0 ] && grep -q 'tudo estável' <<<\"\$saida\""

# Modo seco imprime o comando e não roda nada.
saida="$(ESTAB_VAGA="" bash "$raiz/scripts/estabilidade.sh" --seco --go --alvos-go "$tmp/alvos" 2>&1)"
confere "--seco imprime o comando com test-api.sh e -shuffle=on" "grep -q 'test-api.sh -v -shuffle=on -count=5 -timeout=30m -run' <<<\"\$saida\""

# Descoberta pelo git: mudança só num helper do _test.go seleciona todos os testes do arquivo; base inválida falha alto.
r="$tmp/repo"; mkdir -p "$r/scripts" "$r/api/pkg"
cp "$raiz/scripts/estabilidade.sh" "$r/scripts/"
cat >"$r/api/pkg/h_test.go" <<'EOF'
package pkg

import "testing"

func ajuda() int { return 1 }

func TestA(t *testing.T) { _ = ajuda() }

func TestB(t *testing.T) {}
EOF
g() { git -C "$r" -c user.email=a@nitrous.test -c user.name=t "$@"; }
g init -q -b main && g add -A && g commit -q -m base
sed -i 's/return 1/return 2/' "$r/api/pkg/h_test.go"
saida="$(ESTAB_VAGA="" bash "$r/scripts/estabilidade.sh" --seco --go --base main 2>&1)"
confere "helper alterado seleciona todos os testes do arquivo" "grep -q '(TestA|TestB)' <<<\"\$saida\""
g checkout -q -- . && sed -i 's/func TestB(t \*testing.T) {}/func TestB(t *testing.T) { _ = 1 }/' "$r/api/pkg/h_test.go"
saida="$(ESTAB_VAGA="" bash "$r/scripts/estabilidade.sh" --seco --go --base main 2>&1)"
confere "só um Test alterado seleciona só ele" "grep -q '\^(TestB)' <<<\"\$saida\""
saida="$(ESTAB_VAGA="" bash "$r/scripts/estabilidade.sh" --seco --go --base nao-existe 2>&1)" && cod=0 || cod=$?
confere "--base inexistente sai com 2" "[ $cod -eq 2 ]"

exit $falhou
