#!/usr/bin/env bash
# CD-29: regras de retenção e de prazo das cópias de segurança. Só decide: não apaga, não lê o disco nem conhece servidor.
# Em diarias e ultimas, a entrada é um caminho por linha, com AAAAMMDD-HHMMSS no nome, e a saída são os que podem ser apagados.
#   retencao-copias.sh diarias DIAS RECEM               fica a mais nova de cada dia, nos DIAS dias mais recentes
#   retencao-copias.sh ultimas LIMITE RECEM             ficam as LIMITE mais novas (sob demanda e antes de deploy)
#   retencao-copias.sh pedido-vencido CRIADO AGORA      (em segundos) sai com 0 quando o pedido passou de 15 minutos
#   retencao-copias.sh intervalo-cumprido ULTIMA AGORA  sai com 0 quando passaram 30 minutos (ULTIMA vazia: nunca houve)
# RECEM é o caminho da cópia recém-feita: fica sempre, mesmo com o relógio atrasado, e ocupa um lugar na conta.
set -euo pipefail

prazo_do_pedido=900
intervalo_minimo=1800

# «AAAAMMDD-HHMMSS caminho»; linha sem data no nome não entra, e por isso nunca é apagada
datar() { sed -n 's|^.*\([0-9]\{8\}-[0-9]\{6\}\)[^/]*$|\1 &|p'; }
outras() { awk -v recem="$1" '$0 != recem' | datar | LC_ALL=C sort -r; }

case "${1:-}" in
  diarias)
    dia="$(printf '%s\n' "$3" | datar | cut -c1-8)"
    outras "$3" | awk -v dias="$2" -v dia="$dia" '
      BEGIN { visto[dia] = 1; n = 1 }
      { d = substr($1, 1, 8); caminho = substr($0, 17)
        if (d in visto || n >= dias) print caminho; else { visto[d] = 1; n++ } }'
    ;;
  ultimas) outras "$3" | tail -n +"$2" | cut -c17- ;;
  pedido-vencido) (($3 - $2 > prazo_do_pedido)) ;;
  intervalo-cumprido) [ -z "$2" ] || (($3 - $2 >= intervalo_minimo)) ;;
  *) echo "uso: $0 diarias|ultimas|pedido-vencido|intervalo-cumprido ..." >&2; exit 2 ;;
esac
