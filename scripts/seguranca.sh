#!/usr/bin/env bash
# Verificações de segurança da CI (SEG-02): Trivy (dependências Go e pnpm, Dockerfiles, imagens) e Gitleaks (segredos no repositório).
# Tudo roda em contêineres (nada a instalar), com cache dos bancos de vulnerabilidades no volume nitrous-trivy-cache, para a CI ficar rápida.
#   bash scripts/seguranca.sh deps               Trivy nas dependências (go.mod, pnpm-lock) e nos Dockerfiles
#   bash scripts/seguranca.sh imagem IMAGEM...   Trivy nas imagens já construídas (vulnerabilidades de SO e de binário)
#   bash scripts/seguranca.sh segredos           Gitleaks no histórico e na árvore
#   bash scripts/seguranca.sh tudo [IMAGEM...]   os três
# Reprova com HIGH ou CRITICAL que TENHA correção publicada (--ignore-unfixed: sem correção não há o que fazer, e entra no relatório
# informativo). Riscos aceitos ficam em .trivyignore.yaml (cada item com justificativa e validade) e .gitleaks.toml/.gitleaksignore.
# CI_LOCAL_PULAR_SEGURANCA=1 pula tudo (usado em ci-local.sh). Pré-commit: scripts/pre-commit-gitleaks.sh instalar.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

TRIVY_IMG="${NITROUS_TRIVY_IMAGE:-aquasec/trivy:0.76.2}"
GITLEAKS_IMG="${NITROUS_GITLEAKS_IMAGE:-zricethezav/gitleaks:v8.30.1}"
SEVERIDADE="HIGH,CRITICAL"

if [ -n "${CI_LOCAL_PULAR_SEGURANCA:-}" ]; then echo "segurança pulada (CI_LOCAL_PULAR_SEGURANCA)"; exit 0; fi

# Sem rede o Trivy não baixa o banco de vulnerabilidades: isso é AVISO (a varredura não aconteceu), não falha da CI. Achado real
# (exit 1 com o banco carregado) continua reprovando. Só vale o aviso quando a saída traz a falha do download do banco.
trivy() {
  local saida rc=0
  saida="$(mktemp)"
  docker run --rm -v nitrous-trivy-cache:/root/.cache -v "$PWD":/src:ro -v /var/run/docker.sock:/var/run/docker.sock "$TRIVY_IMG" "$@" 2>&1 | tee "$saida" || rc=${PIPESTATUS[0]}
  if [ "$rc" -ne 0 ] && grep -qiE 'failed to download (vulnerability )?DB|DB error|failed to download artifact|unable to download|dial tcp|no such host|TLS handshake timeout|i/o timeout|connection refused' "$saida" \
     && ! grep -qE 'Total: [1-9]' "$saida"; then
    echo "AVISO: o Trivy não conseguiu baixar o banco de vulnerabilidades (sem rede?); varredura NÃO feita. Rode de novo com rede." >&2
    rc=0
  fi
  rm -f "$saida"
  return "$rc"
}

deps() {
  echo "--- Trivy: dependências (go.mod, pnpm-lock.yaml) e Dockerfiles"
  trivy fs --scanners vuln,misconfig --severity "$SEVERIDADE" --ignore-unfixed --ignorefile /src/.trivyignore.yaml \
    --skip-dirs node_modules --skip-dirs .git --skip-dirs e2e/node_modules --exit-code 1 --no-progress /src
}

imagem() {
  [ $# -gt 0 ] || { echo "informe a(s) imagem(ns)" >&2; return 2; }
  local img
  for img in "$@"; do
    echo "--- Trivy: imagem $img"
    trivy image --scanners vuln --severity "$SEVERIDADE" --ignore-unfixed --ignorefile /src/.trivyignore.yaml --exit-code 1 --no-progress "$img"
  done
}

segredos() {
  # O worktree não leva o .git para dentro do contêiner: a árvore vem de `git archive` (só arquivos versionados; .env e node_modules
  # ficam de fora) e o histórico, de um clone espelho local (rápido, usa links rígidos).
  local tmp; tmp="$(mktemp -d)"
  trap 'rm -rf "$tmp"' RETURN
  mkdir "$tmp/arvore"; git archive HEAD | tar -x -C "$tmp/arvore"
  git clone -q --mirror "$PWD" "$tmp/historico.git"
  cp .gitleaks.toml "$tmp/"
  if [ -f .gitleaksignore ]; then cp .gitleaksignore "$tmp/"; else : > "$tmp/.gitleaksignore"; fi
  echo "--- Gitleaks: árvore do commit atual"
  docker run --rm -v "$tmp":/w:ro "$GITLEAKS_IMG" dir /w/arvore --config /w/.gitleaks.toml --gitleaks-ignore-path /w/.gitleaksignore --redact --no-banner --exit-code 1
  # Histórico: por padrão só os commits novos (desde a base na origin/main); o histórico inteiro é pesado (vários minutos de CPU) e
  # roda com SEG_HISTORICO_COMPLETO=1 (feito uma vez em 30/11/2026: 2769 commits, só 3 falsos positivos de prosa, liberados em .gitleaks.toml).
  local opcoes=() base
  if [ -z "${SEG_HISTORICO_COMPLETO:-}" ] && base="$(git merge-base origin/main HEAD 2>/dev/null)" && [ "$base" != "$(git rev-parse HEAD)" ]; then
    opcoes=(--log-opts "$base..HEAD"); echo "--- Gitleaks: commits novos desde ${base:0:8}"
  elif [ -z "${SEG_HISTORICO_COMPLETO:-}" ]; then echo "--- Gitleaks: sem commits novos além da base; histórico não reescaneado (SEG_HISTORICO_COMPLETO=1 força)"; return 0
  else echo "--- Gitleaks: histórico inteiro"; fi
  docker run --rm --cpus 2 -v "$tmp":/w:ro -e GIT_CONFIG_COUNT=1 -e GIT_CONFIG_KEY_0=safe.directory -e GIT_CONFIG_VALUE_0='*' "$GITLEAKS_IMG" git /w/historico.git --config /w/.gitleaks.toml --gitleaks-ignore-path /w/.gitleaksignore --redact --no-banner --exit-code 1 "${opcoes[@]}"
}

modo="${1:-tudo}"; shift || true
case "$modo" in
  deps) deps ;;
  imagem) imagem "$@" ;;
  segredos) segredos ;;
  tudo) deps; segredos; [ $# -eq 0 ] || imagem "$@" ;;
  *) echo "uso: $0 deps|imagem IMG...|segredos|tudo [IMG...]" >&2; exit 2 ;;
esac
