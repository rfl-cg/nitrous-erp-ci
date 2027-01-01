#!/usr/bin/env bash
# Funções comuns de preparar-valhalla.sh e preparar-photon.sh (MAPA-02/03, docs/modulos/mapas-proprios.md). Não rode direto.
# Regras do projeto: disco nunca abaixo de 20 GB livres (AGENTS.md §4), tarefas pesadas com nice/ionice, nada de download sem pedir.

MAPAS_DIR="${MAPAS_DIR:-$HOME/nitrous-cache/mapas}"
MIN_LIVRE_GB="${MIN_LIVRE_GB:-20}"      # piso inegociável do projeto
MAX_DISCO_PCT="${MAX_DISCO_PCT:-80}"    # o disco nunca passa de 80%

log() { printf '[mapas %s] %s\n' "$(date +%H:%M:%S)" "$*"; }
falha() { log "ERRO: $*" >&2; exit 1; }

# Limites de recurso dos contêineres: nice/ionice só afetam o cliente do Docker, então o contêiner leva peso mínimo de CPU e de disco.
RECURSOS_DOCKER=(--cpu-shares=2 --blkio-weight=10)

# conferir_disco <GB que a tarefa vai ocupar> [pasta]: confere o sistema de arquivos DA PASTA informada (a de saída ou a do download;
# podem ser discos diferentes). Recusa se sobrarem menos de MIN_LIVRE_GB ou se o uso passar de MAX_DISCO_PCT.
conferir_disco() {
  local precisa_gb="$1" dir="${2:-$MAPAS_DIR}"
  mkdir -p "$dir"
  local livre_kb uso_pct
  livre_kb=$(df -Pk "$dir" | awk 'NR==2{print $4}')
  uso_pct=$(df -Pk "$dir" | awk 'NR==2{gsub("%","",$5); print $5}')
  local livre_gb=$((livre_kb / 1024 / 1024))
  log "disco ($dir): ${livre_gb} GB livres, ${uso_pct}% em uso; a tarefa precisa de ~${precisa_gb} GB"
  [ -f "$HOME/nitrous-cache/locks/disco-cheio" ] && falha "disco-guarda marcou o disco como cheio (~/nitrous-cache/locks/disco-cheio)"
  [ "$uso_pct" -ge "$MAX_DISCO_PCT" ] && falha "disco em ${uso_pct}% (limite ${MAX_DISCO_PCT}%)"
  [ $((livre_gb - precisa_gb)) -lt "$MIN_LIVRE_GB" ] && falha "sobrariam $((livre_gb - precisa_gb)) GB livres (mínimo ${MIN_LIVRE_GB} GB)"
  return 0
}

# trava <nome>: uma execução por vez (retomar depois de queda é só rodar de novo).
trava() {
  mkdir -p "$MAPAS_DIR/.locks"
  exec 9>"$MAPAS_DIR/.locks/$1.lock"
  flock -n 9 || falha "já existe uma execução de $1 em andamento"
}

# leve <comando...>: prioridade mínima de CPU e de disco.
leve() { nice -n 19 ionice -c3 "$@"; }

# baixar <url> <arquivo>: retomável (curl -C -), grava em .part e só renomeia no fim.
baixar() {
  local url="$1" dest="$2"
  [ -f "$dest" ] && { log "já existe: $dest"; return 0; }
  log "baixando $url"
  leve curl -fL --retry 5 --retry-delay 5 -C - -o "$dest.part" "$url" || falha "download falhou (rode de novo para retomar)"
  mv "$dest.part" "$dest"
}

# baixar_conferido <url> <arquivo>: baixa o arquivo e o .md5 e confere. Um arquivo que já existe é conferido; se o md5 não bater
# (download cortado ou corrompido), é apagado e baixado de novo (uma vez).
baixar_conferido() {
  local url="$1" dest="$2" tentativa
  for tentativa in 1 2; do
    rm -f "$dest.md5"
    leve curl -fsSL --retry 5 -o "$dest.md5" "$url.md5" || falha "não consegui baixar $url.md5"
    baixar "$url" "$dest"
    if md5_confere "$dest" "$dest.md5"; then log "md5 confere: $dest"; return 0; fi
    log "md5 de $dest não confere; apagando e baixando de novo"
    rm -f "$dest" "$dest.part"
  done
  falha "md5 de $dest continua errado depois de baixar de novo"
}

md5_confere() {
  local esperado atual
  esperado=$(awk '{print $1}' "$2")
  atual=$(leve md5sum "$1" | awk '{print $1}')
  [ -n "$esperado" ] && [ "$esperado" = "$atual" ]
}

# conferir_md5 <arquivo> <arquivo.md5>
conferir_md5() {
  local f="$1" m="$2"
  md5_confere "$f" "$m" || falha "md5 de $f não confere"
}
