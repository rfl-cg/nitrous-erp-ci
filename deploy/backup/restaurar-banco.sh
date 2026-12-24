#!/usr/bin/env bash
# RESTAURAÇÃO REAL do banco a partir do R2: recupera o último estado ou um instante passado (ponto no tempo).
# Rode na VPS. Pare a API ANTES (kamal app stop) para ninguém gravar durante a troca. Passo a passo: docs/PRODUCAO.md §15.
#
#   deploy/backup/restaurar-banco.sh                                    último estado disponível
#   deploy/backup/restaurar-banco.sh --time "2026-11-10 14:30:00-03:00"    volta a esse instante (fuso OBRIGATÓRIO)
#
# VPS NOVA (ainda não existe contêiner do Postgres): NÃO suba o acessório antes. Um cluster zerado arquivaria WAL no mesmo
# prefixo do R2 e misturaria o histórico. Informe as credenciais por arquivo e restaure ANTES de `kamal accessory boot postgres`:
#   deploy/backup/restaurar-banco.sh --env-file /root/walg.env --image <IMAGEM_DO_POSTGRES> [--volume nitrous_prod_pgdata] [--time ...]
# (o arquivo tem WALG_S3_PREFIX, WALG_LIBSODIUM_KEY, AWS_ENDPOINT, AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY, AWS_REGION, AWS_S3_FORCE_PATH_STYLE,
#  WALG_COMPRESSION_METHOD, POSTGRES_USER, POSTGRES_DB; docs/PRODUCAO.md §15 mostra como gerá-lo; permissão 600, apague depois).
#
# O que faz, nesta ordem:
#   0. confere que WALG_LIBSODIUM_KEY abre o backup do bucket (senão para sem tocar em nada);
#   1. confere que o contêiner do Postgres está PARADO (nunca restaura por cima de um banco no ar);
#   2. guarda uma cópia do diretório de dados atual no volume <volume>_antigo_<data-hora> (nada é apagado);
#   3. esvazia o volume do banco e baixa o backup base + WAL do R2 para ele (nitrous-restore);
#   4. você sobe o Postgres (kamal accessory start postgres): ele executa a recuperação sozinho e promove ao chegar no alvo.
# Depois de conferir que está tudo certo (kamal app boot; telas e dados), apague a cópia antiga:  docker volume rm <volume>_antigo_...
# Variáveis: NITROUS_PG_CONTAINER (padrão nitrous-postgres), NITROUS_RESTORE_NETWORK (rede Docker, só em ensaio).
# --time só aceita AAAA-MM-DD[ T]HH:MM:SS[.f] seguido de Z, ±HH, ±HH:MM ou ±HHMM; dd/mm/aaaa e horário sem fuso são recusados
# antes de tocar em qualquer coisa. A confirmação mostra o instante normalizado em UTC e em Brasília.
# Use --yes para não pedir confirmação.
set -euo pipefail

container="${NITROUS_PG_CONTAINER:-nitrous-postgres}"
args=(); sim=0; envfile=""; imagem=""; volume=""
while [ $# -gt 0 ]; do
  case "$1" in
    --yes) sim=1; shift ;;
    --env-file) envfile="$2"; shift 2 ;;
    --image) imagem="$2"; shift 2 ;;
    --volume) volume="$2"; shift 2 ;;
    *) args+=("$1"); shift ;;
  esac
done

tmp="$(mktemp)"; chmod 600 "$tmp"; trap 'rm -f "$tmp"' EXIT
if docker container inspect "$container" >/dev/null 2>&1 && [ -z "$envfile" ]; then
  [ "$(docker inspect -f '{{.State.Running}}' "$container")" = "false" ] || { echo "O Postgres está rodando. Pare antes: kamal accessory stop postgres" >&2; exit 1; }
  volume="$(docker inspect -f '{{range .Mounts}}{{if eq .Destination "/var/lib/postgresql/data"}}{{.Name}}{{end}}{{end}}' "$container")"
  [ -n "$volume" ] || { echo "Não achei o volume de dados do $container." >&2; exit 1; }
  imagem="$(docker inspect -f '{{.Config.Image}}' "$container")"
  docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$container" | grep -E '^(WALG_|AWS_|POSTGRES_USER=|POSTGRES_DB=|PGUSER=|PGDATABASE=)' > "$tmp"
else
  # Sem contêiner (VPS nova): as credenciais e a imagem vêm por argumento, e o contêiner do banco NÃO pode existir ainda.
  if [ -z "$envfile" ] || [ -z "$imagem" ]; then
    echo "O contêiner $container não existe. Numa VPS nova NÃO o crie antes de restaurar: informe --env-file e --image (veja o cabeçalho deste script e docs/PRODUCAO.md §15)." >&2
    exit 1
  fi
  docker container inspect "$container" >/dev/null 2>&1 && { echo "O contêiner $container existe; para restaurar por ele, rode sem --env-file (e com o banco parado)." >&2; exit 1; }
  cp "$envfile" "$tmp"
  : "${volume:=nitrous_prod_pgdata}"
fi
grep -q '^WALG_S3_PREFIX=' "$tmp" || { echo "WALG_S3_PREFIX não encontrado nas credenciais." >&2; exit 1; }

# A chave de criptografia do backup (WALG_LIBSODIUM_KEY) tem de abrir o bucket ANTES de qualquer coisa: sem ela, ou errada, o script
# para aqui, sem guardar, esvaziar nem baixar nada. Numa VPS nova ela vem no --env-file (docs/PRODUCAO.md §9 e §15).
rede=()
[ -n "${NITROUS_RESTORE_NETWORK:-}" ] && rede=(--network "$NITROUS_RESTORE_NETWORK")
echo "Conferindo a chave do backup no bucket..."
docker run --rm "${rede[@]}" -u postgres --env-file "$tmp" --entrypoint nitrous-chave "$imagem" verificar || {
  echo "Restauração cancelada: o volume NÃO foi tocado. Informe a chave certa (gerenciador de senhas / cópia offline) em WALG_LIBSODIUM_KEY." >&2
  exit 1
}

# O CAMINHO (e a mensagem final) dependem do CONTÊINER: sem contêiner é VPS nova (nada para "start"; o banco é criado com
# `kamal accessory boot`). Já o VOLUME só decide se há algo para guardar: numa 2ª tentativa em VPS nova ele existe (vazio ou com
# uma restauração parcial) e é tratado como qualquer banco existente (guardado em <volume>_antigo_..., depois esvaziado).
vps_nova=0
docker container inspect "$container" >/dev/null 2>&1 || vps_nova=1
tem_volume=1
docker volume inspect "$volume" >/dev/null 2>&1 || tem_volume=0
copia="${volume}_antigo_$(date +%Y%m%d-%H%M%S)"

# Valida o --time ANTES de pedir a confirmação (e de tocar no volume), com o mesmo validador do nitrous-restore (dentro da imagem).
# O pedido é lido como "--time <valor>"; a normalização em UTC é refeita pelo nitrous-restore, com o mesmo resultado.
instante=""
for ((i = 0; i < ${#args[@]}; i++)); do
  if [ "${args[$i]}" = "--time" ]; then
    [ $((i + 1)) -lt ${#args[@]} ] || { echo "--time pede um instante, ex.: \"2026-11-10 14:30:00-03:00\"" >&2; exit 2; }
    instante="${args[$((i + 1))]}"
  fi
done
if [ -n "$instante" ]; then
  mostrado="$(docker run --rm --entrypoint nitrous-alvo-utc "$imagem" --mostrar "$instante")" || exit 2
  echo "Instante da restauração (informado: $instante):"
  echo "$mostrado" | sed 's/^/  /'
fi

if [ "$tem_volume" = 0 ]; then
  echo "Volume $volume ainda não existe: será criado e preenchido com: ${args[*]:-último estado do backup}"
else
  echo "Conteúdo atual do volume $volume será GUARDADO em $copia e substituído por: ${args[*]:-último estado do backup}"
fi
if [ "$sim" != 1 ]; then
  read -r -p "Digite RESTAURAR para continuar: " resp
  [ "$resp" = "RESTAURAR" ] || { echo "Cancelado."; exit 1; }
fi

falhou() {
  echo >&2
  echo "A RESTAURAÇÃO FALHOU. O conteúdo anterior do volume está guardado e não foi apagado: volume $copia" >&2
  echo "Para voltar a ele: docker run --rm -v $volume:/d -v $copia:/de:ro --entrypoint sh $imagem -c 'find /d -mindepth 1 -delete; cp -a /de/. /d/'" >&2
  echo "Corrija a causa (credenciais do R2, rede, backup inexistente) e rode este script de novo (ele guarda o que houver no volume e recomeça)." >&2
}
# Se a CÓPIA falhar, o volume do banco ainda não foi tocado e a cópia é parcial: descarte-a e avise que nada mudou.
# Só depois de a cópia terminar é que vale a mensagem "o conteúdo anterior está guardado" (trap falhou).
copia_falhou() {
  docker volume rm -f "$copia" >/dev/null 2>&1 || true
  echo >&2
  echo "Não consegui guardar a cópia do conteúdo atual; NADA foi alterado (o volume $volume continua como estava)." >&2
}
trap 'rm -f "$tmp"; copia_falhou' ERR

if [ "$tem_volume" = 0 ]; then
  echo "1/3 e 2/3 não se aplicam (volume novo): criando $volume"
  docker volume create "$volume" >/dev/null
  trap 'rm -f "$tmp"; echo "A RESTAURAÇÃO FALHOU. O volume $volume foi criado e pode estar incompleto; corrija a causa e rode este script de novo (ele guarda o que houver no volume e recomeça)." >&2' ERR
else
  echo "1/3 guardando o conteúdo atual do volume em $copia"
  docker volume create "$copia" >/dev/null
  docker run --rm -v "$volume:/de:ro" -v "$copia:/para" --entrypoint sh "$imagem" -c 'cp -a /de/. /para/'
  trap 'rm -f "$tmp"; falhou' ERR

  echo "2/3 esvaziando $volume"
  docker run --rm -v "$volume:/d" --entrypoint sh "$imagem" -c 'find /d -mindepth 1 -delete'
fi

echo "3/3 restaurando do R2"
docker run --rm "${rede[@]}" -u postgres --env-file "$tmp" --entrypoint nitrous-restore -v "$volume:/var/lib/postgresql/data" "$imagem" "${args[@]}"

trap 'rm -f "$tmp"' ERR
echo
if [ "$vps_nova" = 1 ]; then
  echo "Pronto. Agora, NESTA ordem:"
  echo "  1. kamal accessory boot postgres       (cria o contêiner do banco sobre o volume restaurado; ele recupera sozinho)"
  echo "  2. kamal accessory logs postgres       (espere 'database system is ready to accept connections', SEM 'read-only';"
  echo "                                           'ready to accept read-only connections' ainda é a recuperação)"
  echo "  3. kamal setup                         (só depois: constrói e sobe a API)"
else
  echo "Pronto. Agora suba o banco (ele recupera sozinho): kamal accessory start postgres"
  echo "Acompanhe: kamal accessory logs postgres   (espere 'database system is ready to accept connections', SEM 'read-only')"
  echo "Depois: kamal app boot (ou kamal deploy)."
fi
[ "$tem_volume" = 0 ] || echo "Conteúdo anterior do volume: $copia (apague com 'docker volume rm $copia' depois de conferir)."
