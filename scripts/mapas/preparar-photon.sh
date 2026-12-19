#!/usr/bin/env bash
# MAPA-03: prepara o índice de endereços do Photon (Brasil) neste PC, para enviar à VPS (docs/modulos/mapas-proprios.md).
#
#   scripts/mapas/preparar-photon.sh [--dump ARQUIVO.jsonl.zst | --baixar] [--saida PASTA] [--refazer] [--gb N] [--paises br]
#
# O Photon não publica extrato só do Brasil: baixa-se o dump da América do Sul (~2,3 GB) e a importação filtra por país (-country-codes br).
# --baixar   baixa o dump jsonl da América do Sul (graphhopper, retomável) e confere o md5
# --saida    padrão ~/nitrous-cache/mapas/photon (a pasta photon_data fica dentro; é o volume do contêiner)
# --gb       espaço estimado (padrão 40 para o Brasil; use 2 num dump pequeno)
# Resultado: SAIDA/photon_data. Nada é enviado nem implantado.
set -euo pipefail
source "$(dirname "$0")/lib.sh"
RAIZ="$(cd "$(dirname "$0")/../.." && pwd)"

IMAGEM="${PHOTON_IMAGEM:-nitrous-photon:1.3.0}"
URL_DUMP="${URL_DUMP:-https://download1.graphhopper.com/public/south-america/photon-dump-south-america-1.0-latest.jsonl.zst}"
DUMP="" BAIXAR=0 REFAZER=0 GB=40 PAISES="br" SAIDA="$MAPAS_DIR/photon" CPUS="${CPUS:-2}" HEAP="${PHOTON_HEAP:-3g}"
while [ $# -gt 0 ]; do
  case "$1" in
    --dump) DUMP="$2"; shift 2 ;;
    --baixar) BAIXAR=1; shift ;;
    --saida) SAIDA="$2"; shift 2 ;;
    --refazer) REFAZER=1; shift ;;
    --gb) GB="$2"; shift 2 ;;
    --paises) PAISES="$2"; shift 2 ;;
    -h|--help) sed -n 2,10p "$0"; exit 0 ;;
    *) falha "argumento desconhecido: $1" ;;
  esac
done
[ -n "$SAIDA" ] || falha "--saida vazio"
command -v docker >/dev/null || falha "Docker é obrigatório"
trava photon

if [ -z "$DUMP" ]; then
  DUMP="$MAPAS_DIR/photon-dump-south-america-1.0-latest.jsonl.zst"
  if [ "$BAIXAR" = 1 ]; then
    conferir_disco 3 "$MAPAS_DIR"   # o dump da América do Sul tem ~2,3 GB
    baixar_conferido "$URL_DUMP" "$DUMP"   # confere o md5 também de um arquivo que já existia; errado = baixa de novo
  fi
fi
[ -f "$DUMP" ] || falha "dump não encontrado: $DUMP (use --baixar ou --dump)"
[ ! -f "$DUMP.md5" ] || md5_confere "$DUMP" "$DUMP.md5" || falha "md5 do dump não confere (apague-o e use --baixar)"
# pico em disco: a pasta nova (.novo) existe ao mesmo tempo que a antiga, então uma reconstrução ocupa o dobro
PICO_GB="$GB"
if [ -d "$SAIDA/photon_data" ] && [ "$REFAZER" = 1 ]; then PICO_GB=$((GB * 2)); fi
conferir_disco "$PICO_GB" "$(dirname "$SAIDA")"

# imagem própria (o projeto Photon não publica imagem oficial): deploy/photon/Dockerfile, JAR com versão e sha256 fixos
if ! docker image inspect "$IMAGEM" >/dev/null 2>&1; then
  log "construindo $IMAGEM"
  leve docker build -t "$IMAGEM" "$RAIZ/deploy/photon" || falha "build da imagem falhou"
fi

if [ -d "$SAIDA/photon_data" ]; then
  if [ "$REFAZER" = 0 ]; then
    log "índice já pronto em $SAIDA/photon_data (use --refazer para reconstruir)"
  fi
fi
if [ ! -d "$SAIDA/photon_data" ] || [ "$REFAZER" = 1 ]; then
  # importa numa pasta temporária e só troca no fim: uma queda no meio nunca deixa um índice pela metade no lugar do bom
  rm -rf "${SAIDA:?}.novo"; mkdir -p "$SAIDA.novo"
  log "importando ($PAISES) com $IMAGEM, heap $HEAP"
  # o zstd roda dentro da imagem (o host não precisa dele); o JAR lê o dump da entrada padrão
  zstd_dump() { docker run --rm -v "$(dirname "$DUMP"):/dump:ro" --entrypoint zstd "$IMAGEM" --stdout -d "/dump/$(basename "$DUMP")"; }
  zstd_dump | leve docker run --rm -i --name nitrous-photon-import --cpus="$CPUS" "${RECURSOS_DOCKER[@]}" --user "$(id -u):$(id -g)" \
    -e JAVA_TOOL_OPTIONS="-Xmx$HEAP" -v "$SAIDA.novo:/photon" "$IMAGEM" \
    import -import-file - -country-codes "$PAISES" -data-dir /photon -languages pt,en
  [ -d "$SAIDA.novo/photon_data" ] || falha "a importação não gerou photon_data"
  rm -rf "${SAIDA:?}.antigo"
  [ -d "$SAIDA" ] && mv "$SAIDA" "$SAIDA.antigo"
  mv "$SAIDA.novo" "$SAIDA"
  rm -rf "${SAIDA:?}.antigo"
fi
log "pronto. Tamanho:"; du -sh "$SAIDA/photon_data" | sed 's/^/  /'
log "próximo passo: docs/modulos/mapas-proprios.md §4 (rsync para a VPS)"
