#!/bin/bash
# IA-V2-10: roda a bateria de avaliação do Assistente (docs/modulos/assistente-avaliacao.md) contra o provedor CONFIGURADO NO AMBIENTE e imprime
# a nota, os tokens e o custo estimado. GASTA DINHEIRO DE VERDADE com a chave do provedor: só sob comando, nunca na CI (o teste recusa CI e GITHUB_ACTIONS).
# Uso:   bash scripts/avaliar-assistente.sh                 # provedor de NITROUS_IA_PROVEDOR (vazio = deepseek), chaves em deploy/.env
#        NITROUS_AVALIACAO_FILTRO=e bash scripts/avaliar-assistente.sh      # só os casos cujo id começa com «e» (estoque)
#        NITROUS_AVALIACAO_ENXUTO=1 bash scripts/avaliar-assistente.sh      # com os resultados enxutos ligados (IA-V2-04)
#        NITROUS_AVALIACAO_SOB_DEMANDA=1 bash scripts/avaliar-assistente.sh # com ferramentas sob demanda ligadas (IA-V2-01)
# A chave nunca é impressa nem gravada. Sem a chave do provedor o teste falha antes de qualquer chamada.
set -euo pipefail
cd "$(dirname "$0")/.."
if [ -n "${CI:-}" ] || [ -n "${GITHUB_ACTIONS:-}" ]; then echo "recusado: a avaliação com provedor real não roda na CI" >&2; exit 2; fi
if [ -f deploy/.env ]; then set -a; . deploy/.env; set +a; fi
cd api
NITROUS_AVALIACAO_REAL=1 go test -count=1 -v -run 'TestIAAvaliacaoReal$' ./internal/assistente/avaliacao/
