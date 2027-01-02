-- CD-35 (73A): e-mail da empresa (contato@, suporte@, financeiro@). Guarda o que o Worker do Cloudflare entrega em
-- POST /v1/entrada/correio. Tabelas da plataforma: sem tenant_id, só o nitrous_sys (a empresa nunca as lê).
-- +goose Up
SET LOCAL lock_timeout = '10s';

-- endereços aceitos: só a parte antes do «@» (o domínio vem de NITROUS_CORREIO_DOMINIO)
CREATE TABLE plataforma_correio_enderecos (
  id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  local     text NOT NULL UNIQUE CHECK (local ~ '^[a-z0-9][a-z0-9._-]{0,63}$' AND local <> 'outros'),
  nome      text NOT NULL CHECK (length(nome) BETWEEN 1 AND 80),
  ativo     boolean NOT NULL DEFAULT true,
  criado_em timestamptz NOT NULL DEFAULT now()
);
INSERT INTO plataforma_correio_enderecos (local, nome) VALUES ('contato', 'Contato'), ('suporte', 'Suporte'), ('financeiro', 'Financeiro');

-- remetente (endereço) ou domínio («@dominio») que não é guardado; só se conta
CREATE TABLE plataforma_correio_bloqueios (
  id               uuid PRIMARY KEY,
  remetente        text NOT NULL UNIQUE CHECK (length(remetente) BETWEEN 2 AND 320 AND remetente = lower(remetente)),
  motivo           text NOT NULL DEFAULT '' CHECK (length(motivo) <= 500),
  recusadas        bigint NOT NULL DEFAULT 0,
  ultima_recusa_em timestamptz,
  criado_em        timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE plataforma_correio_conversas (
  id                 uuid PRIMARY KEY,
  caixa              text NOT NULL CHECK (length(caixa) BETWEEN 1 AND 64), -- a parte local do endereço, ou «outros»
  participante       text NOT NULL CHECK (length(participante) <= 320),
  participante_nome  text NOT NULL DEFAULT '' CHECK (length(participante_nome) <= 200),
  assunto            text NOT NULL DEFAULT '' CHECK (length(assunto) <= 998),
  assunto_base       text NOT NULL DEFAULT '' CHECK (length(assunto_base) <= 998), -- sem «Re:», para juntar a conversa
  estado             text NOT NULL DEFAULT 'nova' CHECK (estado IN ('nova', 'aberta', 'arquivada', 'descartada')),
  estado_em          timestamptz NOT NULL,
  empresa_id         uuid,  -- conferida por uma pessoa; nunca pelo remetente do e-mail
  chamado_id         uuid,
  ultima_mensagem_em timestamptz NOT NULL,
  criado_em          timestamptz NOT NULL
);
CREATE INDEX plataforma_correio_conversas_lista ON plataforma_correio_conversas (estado, ultima_mensagem_em DESC, id);
CREATE INDEX plataforma_correio_conversas_juntar ON plataforma_correio_conversas (caixa, participante, assunto_base, ultima_mensagem_em DESC);

CREATE TABLE plataforma_correio_mensagens (
  id            uuid PRIMARY KEY,
  conversa_id   uuid NOT NULL REFERENCES plataforma_correio_conversas (id) ON DELETE CASCADE,
  sentido       text NOT NULL CHECK (sentido IN ('entrada', 'saida')),
  message_id    text NOT NULL CHECK (length(message_id) BETWEEN 1 AND 998),
  envelope_para text NOT NULL DEFAULT '' CHECK (length(envelope_para) <= 320),
  envelope_de   text NOT NULL DEFAULT '' CHECK (length(envelope_de) <= 320),
  in_reply_to   text NOT NULL DEFAULT '' CHECK (length(in_reply_to) <= 998),
  referencias   text[] NOT NULL DEFAULT '{}',
  de            text NOT NULL DEFAULT '' CHECK (length(de) <= 320),
  de_nome       text NOT NULL DEFAULT '' CHECK (length(de_nome) <= 200),
  para          text NOT NULL DEFAULT '',
  cc            text NOT NULL DEFAULT '',
  reply_to      text NOT NULL DEFAULT '',
  assunto       text NOT NULL DEFAULT '' CHECK (length(assunto) <= 998),
  texto         text NOT NULL DEFAULT '',
  leitura       text NOT NULL DEFAULT 'completa' CHECK (leitura IN ('completa', 'parcial', 'ilegivel', 'grande_demais', 'sem_espaco')),
  dmarc         text NOT NULL DEFAULT '',
  spf           text NOT NULL DEFAULT '',
  dkim          text NOT NULL DEFAULT '',
  tamanho       bigint NOT NULL DEFAULT 0,
  chave_bruto   text,                       -- nula sem conteúdo guardado ou depois da retenção
  bruto_bytes   bigint NOT NULL DEFAULT 0,  -- quanto o bruto ocupa no armazenamento (0 depois de apagado)
  estado_envio  text NOT NULL DEFAULT '' CHECK (estado_envio IN ('', 'agendada', 'enviando', 'enviada', 'incerta', 'recusada', 'cancelada')),
  agendada_para timestamptz,
  enviada_em    timestamptz,
  recebida_em   timestamptz NOT NULL,
  -- o mesmo e-mail para dois dos nossos endereços entra nas duas caixas; a repetição do mesmo remetente não
  UNIQUE (message_id, envelope_para, envelope_de)
);
CREATE INDEX plataforma_correio_mensagens_conversa ON plataforma_correio_mensagens (conversa_id, recebida_em);
CREATE INDEX plataforma_correio_mensagens_bruto ON plataforma_correio_mensagens (recebida_em) WHERE chave_bruto IS NOT NULL;

CREATE TABLE plataforma_correio_anexos (
  id          uuid PRIMARY KEY,
  mensagem_id uuid NOT NULL REFERENCES plataforma_correio_mensagens (id) ON DELETE CASCADE,
  nome        text NOT NULL CHECK (length(nome) BETWEEN 1 AND 200),
  tipo        text NOT NULL CHECK (length(tipo) BETWEEN 1 AND 200), -- pelo conteúdo, nunca pelo que o remetente declarou
  aviso       text NOT NULL DEFAULT '' CHECK (aviso IN ('', 'executavel', 'macro', 'pagina', 'compactado')),
  tamanho     bigint NOT NULL,
  chave       text NOT NULL,
  criado_em   timestamptz NOT NULL
);
CREATE INDEX plataforma_correio_anexos_mensagem ON plataforma_correio_anexos (mensagem_id);
CREATE INDEX plataforma_correio_anexos_criado ON plataforma_correio_anexos (criado_em);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['plataforma_correio_enderecos','plataforma_correio_bloqueios','plataforma_correio_conversas','plataforma_correio_mensagens','plataforma_correio_anexos'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY sys_console ON %I FOR ALL TO nitrous_sys USING (true) WITH CHECK (true)', t);
    EXECUTE format('REVOKE ALL ON %I FROM PUBLIC', t);
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
      EXECUTE format('REVOKE ALL ON %I FROM nitrous_app', t);
    END IF;
    EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO nitrous_sys', t);
  END LOOP;
END $$;
-- +goose StatementEnd
SELECT app_fk_tenant();

-- +goose Down
DROP TABLE plataforma_correio_anexos, plataforma_correio_mensagens, plataforma_correio_conversas, plataforma_correio_bloqueios, plataforma_correio_enderecos;
