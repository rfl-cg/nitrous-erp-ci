#!/usr/bin/env bash
# MAPA-01 (docs/modulos/mapas-proprios.md): extrai o Brasil do build do planeta do Protomaps (PMTiles, tiles vetoriais do OpenStreetMap)
# para um arquivo único que o mapa vetorial do ERP lê direto do R2 (NITROUS_PMTILES_URL). Não baixa o planeta: o `pmtiles extract`
# lê só as faixas de bytes do recorte pela rede. Este script NÃO envia nada ao R2 (veja «Envio ao R2» abaixo).
#
# Uso:  bash scripts/mapas/preparar-pmtiles.sh [--dry-run] [--maxzoom N] [--bbox O,S,L,N] [--origem URL] [--saida ARQ]
#   --dry-run   só calcula o tamanho do recorte (não grava nada)
#   --maxzoom   15 (padrão: ruas e número de porta, ~5,9 GB), 14 (~3,0 GB) ou 13 (~1,5 GB), medidos na prévia aprovada
#
# Regras do projeto (AGENTS.md §4): disco nunca abaixo de 20 GB livres nem acima de 80% de uso; tarefa pesada com nice/ionice.
# Funções de disco, trava, log e prioridade vêm de scripts/mapas/lib.sh (a mesma dos scripts do Valhalla e do Photon).
set -euo pipefail

PMTILES_VERSAO="1.31.2"
PMTILES_SHA256_LINUX_X86_64="3ed7dbf4ec2e6dfe5e25b6f70d1ffc932729f93c86db353bf514dd71010a312f"
ORIGEM_PADRAO="https://data.source.coop/protomaps/openstreetmap/v4.pmtiles"   # build público do planeta (~135 GB); troque pelo build do dia em https://maps.protomaps.com/builds/
BBOX_BRASIL="-74,-33.8,-34.7,5.3"   # O,S,L,N: retângulo do Brasil usado na prévia

source "$(dirname "$0")/lib.sh"

DRY=0; MAXZOOM=15; BBOX="$BBOX_BRASIL"; ORIGEM="$ORIGEM_PADRAO"; SAIDA=""
while [ $# -gt 0 ]; do
  case "$1" in
    --dry-run) DRY=1 ;;
    --maxzoom) MAXZOOM="$2"; shift ;;
    --bbox) BBOX="$2"; shift ;;
    --origem) ORIGEM="$2"; shift ;;
    --saida) SAIDA="$2"; shift ;;
    -h|--help) sed -n 2,12p "$0"; exit 0 ;;
    *) falha "argumento desconhecido: $1" ;;
  esac
  shift
done
case "$MAXZOOM" in 13|14|15) ;; *) falha "--maxzoom deve ser 13, 14 ou 15" ;; esac
case "$ORIGEM" in https://*) ;; *) falha "--origem precisa ser https://" ;; esac
[ -n "$SAIDA" ] || SAIDA="$MAPAS_DIR/brasil-z${MAXZOOM}-$(date +%Y%m%d).pmtiles"

# GB estimados do recorte (medidos com `pmtiles extract --dry-run`, prévia 02/12/2026), com folga
case "$MAXZOOM" in 15) GB=7 ;; 14) GB=4 ;; 13) GB=2 ;; esac

# binário pinado: baixado uma vez, conferido por SHA-256 (nada de «latest»)
BIN="$MAPAS_DIR/bin/pmtiles-$PMTILES_VERSAO"
if [ ! -x "$BIN" ]; then
  [ "$(uname -s)-$(uname -m)" = "Linux-x86_64" ] || falha "este script baixa o binário Linux x86_64; em outro sistema use PMTILES_BIN=/caminho/do/pmtiles"
fi
if [ -n "${PMTILES_BIN:-}" ]; then BIN="$PMTILES_BIN"
elif [ ! -x "$BIN" ]; then
  conferir_disco 1
  mkdir -p "$MAPAS_DIR/bin"
  tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
  url="https://github.com/protomaps/go-pmtiles/releases/download/v${PMTILES_VERSAO}/go-pmtiles_${PMTILES_VERSAO}_Linux_x86_64.tar.gz"
  log "baixando go-pmtiles v${PMTILES_VERSAO}"
  curl -fsSL --retry 5 -o "$tmp/pm.tgz" "$url" || falha "download do pmtiles falhou"
  echo "${PMTILES_SHA256_LINUX_X86_64}  $tmp/pm.tgz" | sha256sum -c - >/dev/null || falha "SHA-256 do pmtiles não confere"
  tar -xzf "$tmp/pm.tgz" -C "$tmp" pmtiles
  install -m 0755 "$tmp/pmtiles" "$BIN"
fi

if [ "$DRY" = 1 ]; then
  log "dry-run: recorte $BBOX até o zoom $MAXZOOM"
  leve "$BIN" extract "$ORIGEM" "$SAIDA" --bbox="$BBOX" --maxzoom="$MAXZOOM" --dry-run
  exit 0
fi

[ -e "$SAIDA" ] && { log "já existe: $SAIDA (apague para refazer)"; exit 0; }
conferir_disco "$GB" "$(dirname "$SAIDA")"
trava pmtiles
trap 'rm -f "$SAIDA.part"; [ -z "${tmp:-}" ] || rm -rf "$tmp"' EXIT INT TERM   # extração cortada não deixa .part pelo caminho
log "extraindo $BBOX (zoom até $MAXZOOM) de $ORIGEM para $SAIDA"
# --download-threads baixo: o servidor público é de graça, e a máquina tem outras tarefas
leve "$BIN" extract "$ORIGEM" "$SAIDA.part" --bbox="$BBOX" --maxzoom="$MAXZOOM" --download-threads=4 || { rm -f "$SAIDA.part"; falha "extração falhou (rode de novo)"; }
mv "$SAIDA.part" "$SAIDA"
"$BIN" verify "$SAIDA" >/dev/null || falha "pmtiles verify reprovou $SAIDA"
log "pronto: $(du -h "$SAIDA" | cut -f1)  $SAIDA"
cat <<FIM

Envio ao R2 (NÃO feito por este script; precisa do OK do Rafael e das chaves do bucket):
  # rclone (remote «r2» configurado com o endpoint https://<ACCOUNT_ID>.r2.cloudflarestorage.com)
  rclone copyto "$SAIDA" r2:<BUCKET>/mapas/brasil.pmtiles --s3-upload-cutoff 200M --s3-chunk-size 64M --progress
  # ou aws cli
  aws s3 cp "$SAIDA" s3://<BUCKET>/mapas/brasil.pmtiles --endpoint-url https://<ACCOUNT_ID>.r2.cloudflarestorage.com
  # CORS do bucket: AllowedOrigins = domínio do ERP; AllowedMethods = GET, HEAD; AllowedHeaders = Range, If-Match; ExposeHeaders = ETag, Content-Range
  # depois: NITROUS_PMTILES_URL=https://<dominio-publico-do-bucket>/mapas/brasil.pmtiles  (o domínio entra sozinho no connect-src da CSP)
FIM
