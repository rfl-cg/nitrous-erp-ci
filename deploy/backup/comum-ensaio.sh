# Partes comuns dos ensaios de backup com Docker (carregado com `source`, não é um comando): S3 local (LocalStack), ambiente do
# WAL-G e contagem de todas as tabelas. Usado por testar-restauracao-local.sh e testar-atualizacao-banco.sh.

# $1 = nome do contêiner, $2 = rede, $3 = bucket, $4 = imagem (opcional). Define $porta (HTTP do S3 no host).
sobe_s3() {
  local saude
  docker run -d --name "$1" --network "$2" -p 127.0.0.1::4566 -e SERVICES=s3 "${4:-localstack/localstack:3.8}" >/dev/null
  porta="$(docker port "$1" 4566/tcp | head -1 | sed 's/.*://')"
  for _ in $(seq 1 60); do
    saude="$(curl -s "http://127.0.0.1:$porta/_localstack/health" || true)"
    case "$saude" in *'"s3": "available"'*|*'"s3": "running"'*) break ;; esac
    sleep 2
  done
  curl -fsS -X PUT "http://127.0.0.1:$porta/$3" >/dev/null
}

# $1 = contêiner do S3, $2 = bucket, $3 = chave do backup. Define o vetor env_s3 (pares "-e" "VAR=valor").
ambiente_s3() {
  env_s3=(-e "WALG_S3_PREFIX=s3://$2/pg" -e "AWS_ENDPOINT=http://$1:4566" -e AWS_ACCESS_KEY_ID=test -e AWS_SECRET_ACCESS_KEY=test
          -e AWS_REGION=us-east-1 -e AWS_S3_FORCE_PATH_STYLE=true -e WALG_COMPRESSION_METHOD=zstd -e WALG_PREVENT_WAL_OVERWRITE=true
          -e "WALG_LIBSODIUM_KEY=$3")
}

# Uma linha "esquema.tabela linhas" para cada tabela do banco.
SQL_CONTAGENS="select format('%s.%s %s', table_schema, table_name, (xpath('/row/c/text()', query_to_xml(format('select count(*) as c from %I.%I', table_schema, table_name), false, true, '')))[1])
  from information_schema.tables where table_type = 'BASE TABLE' and table_schema not in ('pg_catalog', 'information_schema') order by 1"
