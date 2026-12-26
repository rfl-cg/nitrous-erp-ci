#!/bin/bash
# Enfileira um teste Go com banco PRÓPRIO (recriado do zero) no vaga-teste, como unidade systemd --user (sobrevive ao terminal).
# Uso: bash scripts/teste-banco-fila.sh <nome> '<regex do -run>' [pacotes...]   (rode na raiz do worktree)
# Log: ~/nitrous-cache/logs/go-<nome>.log (termina com «== FIM rc=N»). O banco é apagado no fim.
# Por que assim: test-api.sh não cria o banco; comando de systemd-run que começa com $HOME quebra; teste fora da fila trava o PC.
set -eu
n=$1; r=$2; shift 2; pk="${*:-./internal/app/}"
db=nitrous_test_$n; w=$(pwd); L=$HOME/nitrous-cache/logs; mkdir -p "$L"
P(){ docker exec -i nitrous-dev-postgres-1 psql -U nitrous -d postgres -qc "$1"; }
P "DROP DATABASE IF EXISTS $db WITH (FORCE)"; P "CREATE DATABASE $db"
systemctl --user reset-failed "nitrous-go-$n" 2>/dev/null || true
systemd-run --user --unit="nitrous-go-$n" --working-directory="$w" -p MemoryMax=4G \
  --setenv=PATH="$HOME/.local/opt/go/bin:$HOME/.local/opt/node/bin:$HOME/.local/bin:/usr/local/bin:/usr/bin:/bin" --setenv=HOME="$HOME" \
  /bin/bash -c "NITROUS_TEST_DB=$db nice -n 10 $HOME/.local/bin/vaga-teste bash scripts/test-api.sh -timeout 90m -run '$r' $pk > $L/go-$n.log 2>&1; rc=\$?; docker exec -i nitrous-dev-postgres-1 psql -U nitrous -d postgres -qc 'DROP DATABASE IF EXISTS $db WITH (FORCE)'; echo \"== FIM rc=\$rc \$(date +%H:%M)\" >> $L/go-$n.log"
echo "na fila: nitrous-go-$n (log $L/go-$n.log)"
