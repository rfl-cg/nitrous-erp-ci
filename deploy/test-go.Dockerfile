# Imagem para rodar os testes Go da API no Windows (via Docker).
# Igual à golang:1.27.5, mas com o xmllint (libxml2-utils), exigido por fiscal/nfse e fiscal/sefaz.
FROM golang:1.27.5
RUN apt-get update && apt-get install -y --no-install-recommends libxml2-utils \
    && rm -rf /var/lib/apt/lists/*
