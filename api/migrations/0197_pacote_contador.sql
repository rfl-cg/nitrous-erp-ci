-- +goose Up
-- YT-05: pacote do contador (ZIP mensal de XML de notas emitidas e recebidas, com os eventos, e resumo em PDF e CSV).
-- Duas tabelas por empresa: a configuração do envio automático (uma linha) e o histórico dos pacotes gerados.

CREATE TABLE pacote_contador_config (
  tenant_id     uuid PRIMARY KEY REFERENCES tenants(id),
  ativo         boolean NOT NULL DEFAULT false,
  dia           smallint NOT NULL DEFAULT 5 CHECK (dia BETWEEN 1 AND 28),
  email         text NOT NULL DEFAULT '',
  copia_para    text NOT NULL DEFAULT '',          -- e-mail de quem pediu uma cópia; vazio = sem cópia
  lojas         uuid[] NOT NULL DEFAULT '{}',      -- vazio = todas as lojas da empresa
  conteudo      jsonb NOT NULL DEFAULT '{}',       -- {nfe, nfce, nfse, recebidas, resumo_pdf, resumo_csv}; vazio = tudo
  ultimo_mes    date,                              -- último mês (dia 1) já tratado pelo envio automático: nunca repete o mês
  atualizado_em timestamptz NOT NULL DEFAULT now(),
  atualizado_por uuid
);

CREATE TABLE pacotes_contador (
  id            uuid PRIMARY KEY,
  tenant_id     uuid NOT NULL REFERENCES tenants(id),
  mes           date NOT NULL CHECK (mes = date_trunc('month', mes)::date),
  lojas         uuid[] NOT NULL DEFAULT '{}',      -- as lojas efetivas do pacote (nunca vazio quando pronto)
  todas_lojas   boolean NOT NULL DEFAULT false,    -- o pedido foi «todas as lojas»
  conteudo      jsonb NOT NULL DEFAULT '{}',
  origem        text NOT NULL DEFAULT 'manual' CHECK (origem IN ('manual', 'automatico')),
  como          text NOT NULL DEFAULT 'baixado' CHECK (como IN ('baixado', 'email', 'automatico')),
  status        text NOT NULL DEFAULT 'gerando' CHECK (status IN ('gerando', 'pronto', 'falhou')),
  erro          text NOT NULL DEFAULT '',
  progresso     integer NOT NULL DEFAULT 0,
  total         integer NOT NULL DEFAULT 0,        -- documentos a juntar (XML de notas + eventos)
  qtd_xml       integer NOT NULL DEFAULT 0,
  qtd_eventos   integer NOT NULL DEFAULT 0,
  bytes         bigint NOT NULL DEFAULT 0,
  nome_arquivo  text NOT NULL DEFAULT '',
  arquivo       text NOT NULL DEFAULT '',          -- chave no armazenamento; vazio = arquivo já apagado
  email_para    text NOT NULL DEFAULT '',
  envio_status  text CHECK (envio_status IN ('enviado', 'falhou')),
  envio_erro    text NOT NULL DEFAULT '',
  enviado_em    timestamptz,
  link_expira   timestamptz,
  avisado       boolean NOT NULL DEFAULT false,
  baixado_em    timestamptz,
  created_by    uuid,
  ator_nome     text NOT NULL DEFAULT '',
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX pacotes_contador_lista_idx ON pacotes_contador (tenant_id, created_at DESC);

ALTER TABLE pacote_contador_config ENABLE ROW LEVEL SECURITY;
ALTER TABLE pacotes_contador ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pacote_contador_config USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
CREATE POLICY tenant_isolation ON pacotes_contador USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON pacote_contador_config, pacotes_contador TO nitrous_app;

-- A rotina do envio automático não tem empresa de partida: o papel nitrous_sys só descobre quais empresas ligaram o envio.
-- Todo o resto é lido depois, sob RLS, no contexto da empresa (como em avisos_email, 0061).
GRANT SELECT (tenant_id, ativo) ON pacote_contador_config TO nitrous_sys;
CREATE POLICY sys_listar ON pacote_contador_config FOR SELECT TO nitrous_sys USING (ativo);

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE pacotes_contador, pacote_contador_config;
