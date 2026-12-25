#!/usr/bin/env bash
# MAPA-02: prepara o grafo de rotas do Valhalla neste PC, para depois enviar à VPS (docs/modulos/mapas-proprios.md).
#
#   scripts/mapas/preparar-valhalla.sh [--pbf ARQUIVO.osm.pbf | --baixar] [--saida PASTA] [--refazer] [--gb N] [--cpus N]
#
# --baixar   baixa o extrato do Brasil (Geofabrik, ~2 GB; retomável). Sem --pbf nem --baixar usa ~/nitrous-cache/mapas/brasil-latest.osm.pbf.
# --saida    padrão ~/nitrous-cache/mapas/valhalla (vira /custom_files no contêiner e na VPS)
# --refazer  apaga o grafo anterior e constrói de novo (sem isso, um grafo pronto é mantido: o script é retomável)
# --gb       espaço estimado que a construção ocupa (padrão 30 para o Brasil; use 2 num extrato pequeno)
# Resultado: valhalla_tiles.tar, valhalla.json, admin.sqlite e timezones.sqlite em SAIDA. Nada é enviado nem implantado.
set -euo pipefail
source "$(dirname "$0")/lib.sh"

IMAGEM="${VALHALLA_IMAGEM:-ghcr.io/valhalla/valhalla-scripted:3.9.3}"
URL_BRASIL="${URL_BRASIL:-https://download.geofabrik.de/south-america/brazil-latest.osm.pbf}"
PBF="" BAIXAR=0 REFAZER=0 GB=30 CPUS="${CPUS:-2}" SAIDA="$MAPAS_DIR/valhalla"
while [ $# -gt 0 ]; do
  case "$1" in
    --pbf) PBF="$2"; shift 2 ;;
    --baixar) BAIXAR=1; shift ;;
    --saida) SAIDA="$2"; shift 2 ;;
    --refazer) REFAZER=1; shift ;;
    --gb) GB="$2"; shift 2 ;;
    --cpus) CPUS="$2"; shift 2 ;;
    -h|--help) sed -n 2,11p "$0"; exit 0 ;;
    *) falha "argumento desconhecido: $1" ;;
  esac
done
[ -n "$SAIDA" ] || falha "--saida vazio"
command -v docker >/dev/null || falha "Docker é obrigatório"
command -v jq >/dev/null || falha "jq é obrigatório (sudo apt install jq)"
trava valhalla

if [ -z "$PBF" ]; then
  PBF="$MAPAS_DIR/brasil-latest.osm.pbf"
  if [ "$BAIXAR" = 1 ]; then
    conferir_disco 3 "$MAPAS_DIR"   # o extrato do Brasil tem ~2,1 GB
    baixar_conferido "$URL_BRASIL" "$PBF"   # a Geofabrik publica o .md5 ao lado do .pbf
  fi
fi
[ -f "$PBF" ] || falha "extrato não encontrado: $PBF (use --baixar ou --pbf)"
conferir_disco "$GB" "$SAIDA"

mkdir -p "$SAIDA"
if [ "$REFAZER" = 1 ]; then
  log "refazendo: apagando o grafo anterior em $SAIDA"
  rm -f "${SAIDA:?}/.pronto"
  rm -rf "${SAIDA:?}/valhalla_tiles" "${SAIDA:?}/valhalla_tiles.tar" "${SAIDA:?}/admins.sqlite" "${SAIDA:?}/timezones.sqlite"
fi
# «pronto» é o marcador gravado DEPOIS de tudo (tar, dono dos arquivos, limpeza): um .tar solto pode ser de uma construção que caiu no meio.
if [ -f "$SAIDA/.pronto" ] && [ -f "$SAIDA/valhalla_tiles.tar" ]; then
  log "grafo já pronto em $SAIDA/valhalla_tiles.tar (use --refazer para reconstruir)"
else
  rm -f "${SAIDA:?}/.pronto" "${SAIDA:?}/valhalla_tiles.tar"
  # a imagem constrói a partir de qualquer .pbf em /custom_files; hard link evita copiar 2 GB (cai para cópia entre discos)
  rm -f "${SAIDA:?}/entrada.osm.pbf"
  ln "$PBF" "$SAIDA/entrada.osm.pbf" 2>/dev/null || cp "$PBF" "$SAIDA/entrada.osm.pbf"
  log "construindo o grafo com $IMAGEM ($CPUS CPUs, prioridade mínima)"
  leve docker run --rm --name nitrous-valhalla-build --cpus="$CPUS" "${RECURSOS_DOCKER[@]}" \
    -v "$SAIDA:/custom_files" \
    -e serve_tiles=False -e build_elevation=False -e build_admins=True -e build_time_zones=True \
    -e build_tar=True -e use_tiles_ignore_pbf=True -e server_threads="$CPUS" -e update_existing_config=True \
    "$IMAGEM" || falha "a construção falhou (rode de novo para retomar)"
  # a imagem roda como root: devolve os arquivos ao usuário (senão nem o rsync nem o rm funcionam)
  docker run --rm --entrypoint chown -v "$SAIDA:/custom_files" "$IMAGEM" -R "$(id -u):$(id -g)" /custom_files
  rm -f "${SAIDA:?}/entrada.osm.pbf"
  rm -rf "${SAIDA:?}/valhalla_tiles"   # o servidor lê só o .tar; a pasta de tiles soltos dobraria o espaço
  [ -s "$SAIDA/valhalla_tiles.tar" ] || falha "a construção terminou sem valhalla_tiles.tar"
fi

# limites do serviço: o padrão do Valhalla aceita 20 pontos em optimized_route e 2500 pares na matriz; o ERP pede até 50 pontos
# (medido: 50 pontos levam ~7 s e 100 pontos ~34 s numa thread; 50 é o teto do adaptador, maxValhalla).
CFG="$SAIDA/valhalla.json"
[ -f "$CFG" ] || falha "valhalla.json não foi gerado"
jq '.service_limits.auto.max_locations = 50
  | .service_limits.auto.max_matrix_location_pairs = 2500
  | .service_limits.auto.max_matrix_locations = 50
  | del(.mjolnir.traffic_extract)' "$CFG" > "$CFG.novo" && mv "$CFG.novo" "$CFG"

touch "$SAIDA/.pronto"
log "pronto. Tamanhos:"; du -sh "$SAIDA"/* | sed 's/^/  /'
log "próximo passo: docs/modulos/mapas-proprios.md §4 (rsync para a VPS)"
