#!/usr/bin/env bash
# Gancho de pré-commit (SEG-02, opcional): barra o commit se o que está no stage tiver segredo (Gitleaks em contêiner).
#   bash scripts/pre-commit-gitleaks.sh instalar     grava o gancho em .git/hooks/pre-commit (vale para o worktree atual e os outros do clone)
#   bash scripts/pre-commit-gitleaks.sh              é o que o gancho executa
# Para ignorar uma vez (falso positivo): git commit --no-verify; depois acrescente a exceção em .gitleaks.toml.
set -euo pipefail
raiz="$(git rev-parse --show-toplevel)"
if [ "${1:-}" = instalar ]; then
  gancho="$(git rev-parse --git-path hooks/pre-commit)"
  mkdir -p "$(dirname "$gancho")"
  printf '#!/usr/bin/env bash\nexec bash "$(git rev-parse --show-toplevel)/scripts/pre-commit-gitleaks.sh"\n' > "$gancho"
  chmod +x "$gancho"
  echo "Gancho instalado em $gancho"
  exit 0
fi
command -v docker >/dev/null || { echo "pré-commit Gitleaks: Docker indisponível, pulando" >&2; exit 0; }
img="${NITROUS_GITLEAKS_IMAGE:-zricethezav/gitleaks:v8.30.1}"
tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
cp "$raiz/.gitleaks.toml" "$tmp/"
git diff --cached -U0 --no-color | docker run --rm -i -v "$tmp":/w:ro "$img" stdin --config /w/.gitleaks.toml --redact --no-banner --exit-code 1 \
  || { echo "Gitleaks encontrou possível segredo no que será commitado. Remova-o (e troque a chave, se era real)." >&2; exit 1; }
