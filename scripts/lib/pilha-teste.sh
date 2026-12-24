# Preparo comum das pilhas descartáveis de segurança (carregado por scripts/pentest-scan.sh e deploy/seguranca/zap-baseline.sh):
# banco novo no Postgres de dev, variáveis de conexão dos três papéis e a trava que impede apagar banco que não seja de teste.
# Só funções; quem carrega define o que é próprio (imagem, contêiner, portas, ferramentas).
PILHA_REDE=nitrous-dev_default
PILHA_PSQL="docker exec -i nitrous-dev-postgres-1 psql -U nitrous -d postgres -q -v ON_ERROR_STOP=1"

# Recusa nome de banco que não seja de teste: as duas funções abaixo fazem DROP.
pilha_exigir_banco_teste() {
  case "$1" in
    nitrous_test_*|nitrous_zap_*) ;;
    *) echo "banco recusado: $1 (só nitrous_test_* ou nitrous_zap_*)" >&2; exit 2 ;;
  esac
  [[ "$1" =~ ^nitrous_(test|zap)_[a-z0-9_]+$ ]] || { echo "banco recusado: $1" >&2; exit 2; }
}
# Porta numérica: sem isso `80@evil.com` passaria pela trava de loopback do alvo.
pilha_exigir_porta() { [[ "$2" =~ ^[0-9]+$ ]] || { echo "$1 recusada: '$2' (só dígitos)" >&2; exit 2; }; }

pilha_banco_recriar() { pilha_exigir_banco_teste "$1"; $PILHA_PSQL -c "DROP DATABASE IF EXISTS $1 WITH (FORCE)" -c "CREATE DATABASE $1"; }
pilha_banco_apagar() { pilha_exigir_banco_teste "$1"; $PILHA_PSQL -c "DROP DATABASE IF EXISTS $1 WITH (FORCE)" >/dev/null 2>&1 || true; }

# pilha_env_banco <banco> [senha]: preenche PILHA_ENV_BANCO com os três -e de conexão (senha de dev se não vier senha).
pilha_env_banco() {
  local db=$1 s=${2:-}
  PILHA_ENV_BANCO=(
    -e "NITROUS_DATABASE_URL=postgres://nitrous_app:${s:-nitrous_app}@postgres:5432/$db?sslmode=disable"
    -e "NITROUS_DATABASE_ADMIN_URL=postgres://nitrous:${s:-nitrous}@postgres:5432/$db?sslmode=disable"
    -e "NITROUS_DATABASE_SYS_URL=postgres://nitrous_sys:${s:-nitrous_sys}@postgres:5432/$db?sslmode=disable"
  )
}
