# Postgres 17 de PRODUÇÃO com WAL-G: arquiva o WAL continuamente e faz o backup base no R2 (S3).
# O Kamal não constrói acessórios: construa e publique no registry com deploy/postgres/publicar.sh.
# Contexto de build: deploy/postgres
# Antes de publicar uma versão nova, rode deploy/backup/testar-atualizacao-banco.sh (volume da imagem antiga, restauração e Trivy).

# gosu (o entrypoint larga o root com ele): o binário oficial da etiqueta mais nova, a 1.20, vem compilado com Go 1.24.6, e o
# Trivy reprova a biblioteca padrão dele. Como não há binário oficial corrigido, compilamos o MESMO fonte, no commit da etiqueta
# 1.20 (github.com/tianon/gosu, Apache-2.0), com o Go atual. Para atualizar: troque o commit e a imagem do Go.
FROM golang:1.27.5-trixie AS gosu
ARG GOSU_COMMIT=29b939aa5bd4dc588af765b8248f6e39150d2565
RUN git init -q /src \
 && git -C /src fetch -q --depth 1 https://github.com/tianon/gosu "$GOSU_COMMIT" \
 && git -C /src checkout -q FETCH_HEAD \
 && cd /src \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-d -w" -o /out/gosu .

# Base fixada na versão MENOR. Uma versão menor nova entra trocando esta linha (e lendo as notas da versão); a MAIOR (17) não
# muda sem dump e restauração (o diretório de dados não abre em outra versão maior).
FROM postgres:17.12-trixie

# Versão e checksum do binário oficial (https://github.com/wal-g/wal-g/releases). Para atualizar, troque as duas.
ARG WALG_VERSION=v3.0.10
ARG WALG_SHA256=03ead332e08282be8e57dc10762fd2c418ba6a38262f6e3d096252ef45339fd5
# upgrade: correções de segurança do Debian que a imagem base ainda não trouxe (Trivy, SEG-02), como em deploy/Dockerfile.
# Os pacotes do servidor e do cliente ficam em `hold` durante o upgrade, para a versão menor ser a da etiqueta da base e não a que o repositório
# do PostgreSQL publicar depois.
RUN apt-mark hold postgresql-17 postgresql-client-17 \
 && apt-get update \
 && apt-get -y upgrade \
 && apt-get install -y --no-install-recommends ca-certificates curl jq \
 && curl -fsSL -o /tmp/walg.tar.gz "https://github.com/wal-g/wal-g/releases/download/${WALG_VERSION}/wal-g-pg-24.04-amd64.tar.gz" \
 && echo "${WALG_SHA256}  /tmp/walg.tar.gz" | sha256sum -c - \
 && tar -xzf /tmp/walg.tar.gz -C /tmp \
 && install -m 0755 /tmp/wal-g-pg-24.04-amd64 /usr/local/bin/wal-g \
 && rm -f /tmp/walg.tar.gz /tmp/wal-g-pg-24.04-amd64 \
 && apt-get purge -y --auto-remove curl \
 && apt-mark unhold postgresql-17 postgresql-client-17 \
 && rm -rf /var/lib/apt/lists/* \
 && wal-g --version

COPY --from=gosu /out/gosu /usr/local/bin/gosu
RUN gosu --version && gosu nobody true

# Papel da aplicação (sem superusuário, sem BYPASSRLS): criado na primeira subida do banco, antes das migrations.
COPY init/01-roles.sh /docker-entrypoint-initdb.d/01-roles.sh
COPY bin/ /usr/local/bin/
RUN chmod 0755 /docker-entrypoint-initdb.d/01-roles.sh /usr/local/bin/nitrous-*

# Criptografia no cliente (libsodium, já embutida no binário do WAL-G): backup base e WAL saem cifrados, o R2 só vê bytes ilegíveis.
# WALG_LIBSODIUM_KEY (base64 de 32 bytes, openssl rand -base64 32) vem do segredo do Kamal e NUNCA fica na imagem. Sem ela o
# archive_command e o nitrous-backup falham alto (nitrous-chave) em vez de gravar em claro. O formato da chave é fixo aqui.
ENV WALG_LIBSODIUM_KEY_TRANSFORM=base64

# Variáveis do WAL-G (WALG_S3_PREFIX, AWS_*…) vêm do ambiente do contêiner (Kamal: accessories.postgres.env).
# O archive_command falha de propósito se o R2 estiver inacessível: o Postgres guarda o WAL e tenta de novo, sem perder nada.
# WALG_PREVENT_WAL_OVERWRITE=true (config/deploy.yml) impede que um cluster NOVO sobrescreva, no mesmo prefixo, o WAL de um banco
# anterior: sem isso, subir um Postgres zerado antes de restaurar numa VPS nova destruiria o histórico do R2.
# Confira com `nitrous-backup-status`: se o arquivamento parar, o WAL se acumula no disco.
CMD ["postgres", \
     "-c", "wal_level=replica", \
     "-c", "archive_mode=on", \
     "-c", "archive_command=nitrous-wal-push %p", \
     "-c", "archive_timeout=60", \
     "-c", "timezone=America/Sao_Paulo", \
     "-c", "log_timezone=America/Sao_Paulo", \
     "-c", "log_min_duration_statement=1000"]
