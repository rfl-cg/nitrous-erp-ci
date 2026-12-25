#!/usr/bin/env bash
# QUAL-06/07: roda todos os testes de `node` (*.test.mjs) por glob, sem lista de nomes escrita à mão.
# A lista vem de `git ls-files`; a guarda reprova qualquer *.test.mjs do repositório fora dos padrões
# (fora de e2e/ e node_modules), para um teste novo nunca ficar sem rodar.
# Uso: bash scripts/testes-node.sh   (TESTES_NODE_RAIZ=<dir> troca a raiz, usado no teste da guarda)
set -euo pipefail
cd "${TESTES_NODE_RAIZ:-$(dirname "$0")/..}"

# Pathspecs mágicos `:(glob)`: sem eles, `*` do pathspec do Git atravessa `/` e `tests/*.test.mjs`
# pegaria subpastas sem ninguém decidir isso. Com `:(glob)`, `*` é um nível e `**` é recursivo.
# Decisão de subpastas (QUAL-07): em `tests/` de apps e pacotes vale UM nível (teste em subpasta
# reprova na guarda, para não ficar escondido); em `scripts/` vale recursivo (lib/, testes/ etc.).
PADROES=(
  ':(glob)apps/web/tests/*.test.mjs'
  ':(glob)apps/console/tests/*.test.mjs'
  ':(glob)packages/*/tests/*.test.mjs'
  ':(glob)scripts/**/*.test.mjs'
)

mapfile -t ARQUIVOS < <(git ls-files -- "${PADROES[@]}" | sort -u)

# Guarda: todo *.test.mjs rastreado (ou novo, ainda sem add) fora de e2e/ precisa estar nos padrões.
mapfile -t TODOS < <(git ls-files --cached --others --exclude-standard -- '*.test.mjs' ':!e2e/**' ':!**/node_modules/**' | sort -u)
SOLTOS=()
for f in "${TODOS[@]}"; do
  achou=0
  for g in "${ARQUIVOS[@]}"; do [[ "$f" == "$g" ]] && achou=1 && break; done
  ((achou)) || SOLTOS+=("$f")
done
if ((${#SOLTOS[@]})); then
  echo "ERRO: teste(s) de node fora dos padrões do scripts/testes-node.sh (nunca rodariam):" >&2
  printf '  %s\n' "${SOLTOS[@]}" >&2
  echo "Mova para um dos padrões ou acrescente o padrão em PADROES." >&2
  exit 1
fi
if ((${#ARQUIVOS[@]} == 0)); then
  echo "ERRO: nenhum teste de node encontrado." >&2
  exit 1
fi

echo "testes de node: ${#ARQUIVOS[@]} arquivos"
exec node --test --test-reporter=spec "${ARQUIVOS[@]}"
