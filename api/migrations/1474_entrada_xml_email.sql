-- +goose Up
-- CON-10: XML de compras encaminhado por e-mail. Cada empresa tem um endereço próprio (xml-<código>@entrada.<domínio>);
-- o Cloudflare Email Routing entrega a mensagem a um Worker, que a repassa assinada a POST /v1/entrada/xml.

-- entrada_xml_enderecos: o código aleatório da empresa. Um só ativo por empresa; girar o código desativa o antigo (a linha fica,
-- para um código velho responder igual a um que nunca existiu). remetentes_confiaveis: e-mails ou @domínios; vazio = todo e-mail
-- espera conferência; com lista, só quem está nela importa direto (e só NF-e autorizada, sem falha de DMARC).
CREATE TABLE entrada_xml_enderecos (
  id                     uuid PRIMARY KEY,
  tenant_id              uuid NOT NULL REFERENCES tenants(id),
  loja_id                uuid NOT NULL REFERENCES lojas(id),
  codigo                 text NOT NULL CHECK (codigo ~ '^[a-z2-7]{16}$'),
  ativo                  boolean NOT NULL DEFAULT true,
  remetentes_confiaveis  text[] NOT NULL DEFAULT '{}',
  criado_por             uuid,
  criado_em              timestamptz NOT NULL DEFAULT now(),
  desativado_em          timestamptz
);
CREATE UNIQUE INDEX entrada_xml_enderecos_codigo_uq ON entrada_xml_enderecos (codigo);
CREATE UNIQUE INDEX entrada_xml_enderecos_ativo_uq ON entrada_xml_enderecos (tenant_id) WHERE ativo;

-- entrada_xml_mensagens: o histórico de cada e-mail recebido (remetente mascarado; nada do corpo).
CREATE TABLE entrada_xml_mensagens (
  id                  uuid PRIMARY KEY,
  tenant_id           uuid NOT NULL REFERENCES tenants(id),
  endereco_id         uuid NOT NULL REFERENCES entrada_xml_enderecos(id),
  loja_id             uuid NOT NULL REFERENCES lojas(id),
  mensagem_id         text,
  remetente_mascarado text NOT NULL,
  assunto             text NOT NULL DEFAULT '',
  estado              text NOT NULL CHECK (estado IN ('importada', 'parcial', 'erro', 'aguardando_confirmacao', 'descartada')),
  arquivos            integer NOT NULL DEFAULT 0,
  importadas          integer NOT NULL DEFAULT 0,
  duplicadas          integer NOT NULL DEFAULT 0,
  erros               integer NOT NULL DEFAULT 0,
  nao_suportados      integer NOT NULL DEFAULT 0,
  detalhes            jsonb NOT NULL DEFAULT '[]',
  recebida_em         timestamptz NOT NULL DEFAULT now(),
  decidida_por        uuid,
  decidida_em         timestamptz
);
CREATE INDEX ON entrada_xml_mensagens (tenant_id, recebida_em DESC);
CREATE UNIQUE INDEX entrada_xml_mensagens_msg_uq ON entrada_xml_mensagens (tenant_id, endereco_id, mensagem_id) WHERE mensagem_id IS NOT NULL;

-- entrada_xml_anexos: os anexos que esperam confirmação (remetente fora da lista). Saem quando a mensagem é decidida.
CREATE TABLE entrada_xml_anexos (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  mensagem_id uuid NOT NULL REFERENCES entrada_xml_mensagens(id) ON DELETE CASCADE,
  nome        text NOT NULL,
  conteudo    bytea NOT NULL
);
CREATE INDEX ON entrada_xml_anexos (tenant_id, mensagem_id);

ALTER TABLE entrada_xml_enderecos ENABLE ROW LEVEL SECURITY;
ALTER TABLE entrada_xml_mensagens ENABLE ROW LEVEL SECURITY;
ALTER TABLE entrada_xml_anexos ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON entrada_xml_enderecos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
CREATE POLICY tenant_isolation ON entrada_xml_mensagens USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
CREATE POLICY tenant_isolation ON entrada_xml_anexos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE ON entrada_xml_enderecos TO nitrous_app;
GRANT SELECT, INSERT, UPDATE ON entrada_xml_mensagens TO nitrous_app;
GRANT SELECT, INSERT, DELETE ON entrada_xml_anexos TO nitrous_app;

SELECT app_fk_tenant();

-- O endpoint público resolve o código → empresa sem sessão: nitrous_sys lê só as colunas da resolução, nunca grava nem vê a lista.
GRANT SELECT (id, tenant_id, loja_id, codigo, ativo) ON entrada_xml_enderecos TO nitrous_sys;
CREATE POLICY sys_ler ON entrada_xml_enderecos FOR SELECT TO nitrous_sys USING (true);
-- A rotina que descarta o que esperou conferência por mais de 14 dias só precisa saber de quais empresas (depois roda sob RLS da empresa).
GRANT SELECT (id, tenant_id, estado, recebida_em) ON entrada_xml_mensagens TO nitrous_sys;
CREATE POLICY sys_ler ON entrada_xml_mensagens FOR SELECT TO nitrous_sys USING (true);

-- +goose Down
DROP TABLE entrada_xml_anexos;
DROP TABLE entrada_xml_mensagens;
DROP TABLE entrada_xml_enderecos;
