-- WA-03: operação do WhatsApp da plataforma. Estado da conexão (webhook CONNECTION_UPDATE da Evolution), histórico de mudanças e o sino do console.
-- São tabelas da PLATAFORMA (sem tenant_id, de propósito, como as da migration 0270): pertencem ao dono do produto, o nitrous_app não tem
-- nenhum privilégio nelas e só o nitrous_sys acessa, pela policy sys_console. Ficam fora do teste de isolamento por empresa.
-- +goose Up

-- Uma linha por instância da Evolution (a da plataforma e as das empresas). `em_queda` = há uma queda aberta (o número já esteve conectado e
-- caiu); `queda_notificada` = o aviso dessa queda já saiu (o «voltou» só sai se o aviso da queda saiu); `ultimo_aviso_queda_em` segura a
-- oscilação: quedas em sequência dentro da janela não geram aviso novo.
CREATE TABLE plataforma_whatsapp_estado (
  instancia             text PRIMARY KEY CHECK (instancia ~ '^[A-Za-z0-9_.-]{1,64}$'),
  da_plataforma         boolean NOT NULL DEFAULT false,
  estado                text NOT NULL DEFAULT 'desconhecido' CHECK (estado IN ('desconhecido', 'open', 'connecting', 'close')),
  desde                 timestamptz NOT NULL DEFAULT now(),
  atualizado_em         timestamptz NOT NULL DEFAULT now(),
  conectou_antes        boolean NOT NULL DEFAULT false,
  em_queda              boolean NOT NULL DEFAULT false,
  queda_em              timestamptz,
  queda_notificada      boolean NOT NULL DEFAULT false,
  ultimo_aviso_queda_em timestamptz
);

-- Histórico das mudanças de estado (guardado 90 dias pela rotina de expurgo).
CREATE TABLE plataforma_whatsapp_transicoes (
  id        uuid PRIMARY KEY,
  instancia text NOT NULL,
  de        text NOT NULL,
  para      text NOT NULL,
  em        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX plataforma_whatsapp_transicoes_em ON plataforma_whatsapp_transicoes (em DESC);

-- O sino do console: avisos para o dono da plataforma (a queda do número do WhatsApp é o primeiro).
CREATE TABLE plataforma_sino (
  id        uuid PRIMARY KEY,
  criado_em timestamptz NOT NULL DEFAULT now(),
  nivel     text NOT NULL CHECK (nivel IN ('critico', 'atencao', 'info')),
  area      text NOT NULL,
  titulo    text NOT NULL,
  detalhe   text NOT NULL DEFAULT '',
  lido_em   timestamptz
);
CREATE INDEX plataforma_sino_criado ON plataforma_sino (criado_em DESC);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['plataforma_whatsapp_estado', 'plataforma_whatsapp_transicoes', 'plataforma_sino'] LOOP
    EXECUTE format('REVOKE ALL ON %I FROM PUBLIC', t);
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
      EXECUTE format('REVOKE ALL ON %I FROM nitrous_app', t);
    END IF;
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY sys_console ON %I FOR ALL TO nitrous_sys USING (true) WITH CHECK (true)', t);
  END LOOP;
END $$;
-- +goose StatementEnd
GRANT SELECT, INSERT, UPDATE ON plataforma_whatsapp_estado TO nitrous_sys;
GRANT SELECT, INSERT, DELETE ON plataforma_whatsapp_transicoes TO nitrous_sys;
GRANT SELECT, INSERT, UPDATE, DELETE ON plataforma_sino TO nitrous_sys;

-- +goose Down
DROP TABLE plataforma_sino, plataforma_whatsapp_transicoes, plataforma_whatsapp_estado;
