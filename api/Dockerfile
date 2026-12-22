# Imagem de DESENVOLVIMENTO e E2E (só a API). A imagem de produção, com o app web dentro, é deploy/Dockerfile.
# Build: binário estático Go. Imagem final Debian slim (tem shell e apt; o processo roda como usuário não-root).
# O xmllint (libxml2-utils) valida o XML da NF-e contra o XSD oficial antes de qualquer envio à SEFAZ (docs/modulos/07-fiscal-motor.md).
# O pacote oficial de XSD já vai dentro do binário (go:embed); NITROUS_FISCAL_SCHEMAS_DIR só serve para sobrepô-lo.
FROM golang:1.27.5 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/nitrous ./cmd/nitrous \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/mlfake ./cmd/mlfake \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/shopeefake ./cmd/shopeefake \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/correiosfake ./cmd/correiosfake \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/jadlogfake ./cmd/jadlogfake \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/nuvemshopfake ./cmd/nuvemshopfake \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/shopifyfake ./cmd/shopifyfake \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/trayfake ./cmd/trayfake \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/magalufake ./cmd/magalufake \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/amazonfake ./cmd/amazonfake

FROM debian:12-slim
# upgrade: correções de segurança do Debian que a imagem base ainda não trouxe (Trivy, SEG-02).
RUN apt-get update \
 && apt-get -y upgrade \
 && apt-get install -y --no-install-recommends ca-certificates tzdata libxml2-utils \
 && rm -rf /var/lib/apt/lists/* \
 && mkdir -p /tmp/uploads && chown 65532:65532 /tmp/uploads
COPY --from=build /out/nitrous /nitrous
# Mercado Livre falso, só para o E2E das telas dos canais (scripts/ci-local.sh o sobe em outro contêiner com --entrypoint /mlfake)
COPY --from=build /out/mlfake /mlfake
# Shopee falsa, para o mesmo E2E (CV-07)
COPY --from=build /out/shopeefake /shopeefake
# Correios falsos (CON-03a), para quem quiser a cotação fora da API (o E2E usa o mesmo falso em /v1/teste/correios)
COPY --from=build /out/correiosfake /correiosfake
# Jadlog falsa (CON-03b), mesmo uso
COPY --from=build /out/jadlogfake /jadlogfake
# Nuvemshop falsa, para o mesmo E2E (CON-04)
COPY --from=build /out/nuvemshopfake /nuvemshopfake
# Shopify falsa, para o mesmo E2E (CON-04b)
COPY --from=build /out/shopifyfake /shopifyfake
# Tray falsa, para o mesmo E2E (CON-04c)
COPY --from=build /out/trayfake /trayfake
# Magalu falso, para o mesmo E2E (CON-05)
COPY --from=build /out/magalufake /magalufake
# Amazon falsa, para o mesmo E2E (CON-05b)
COPY --from=build /out/amazonfake /amazonfake
ENV NITROUS_HTTP_ADDR=:8080 NITROUS_UPLOAD_DIR=/tmp/uploads
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/nitrous"]
