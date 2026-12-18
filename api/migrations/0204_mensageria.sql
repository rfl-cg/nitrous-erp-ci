-- V-04 (base): mensageria por canal (WhatsApp para clientes, Telegram para a equipe), com a mesma forma do e-mail:
-- provedor trocável, fila de saída (outbox) com tentativas, espera crescente e «caixa dos mortos», consentimento por
-- contato (LGPD) e limite de envio por empresa. A base só traz o provedor falso (dev e testes); os reais entram nas
-- tarefas CH (whatsmeow e Telegram). Plano: docs/modulos/mensageria.md.

-- +goose Up
-- Um canal por tipo e empresa. As credenciais ficam cifradas no cofre (platform/segredo) e nunca voltam pela API.
CREATE TABLE msg_canais (
  id                  uuid PRIMARY KEY,
  tenant_id           uuid NOT NULL REFERENCES tenants(id),
  tipo                text NOT NULL CHECK (tipo IN ('whatsapp', 'telegram')),
  provedor            text NOT NULL CHECK (provedor IN ('fake', 'whatsmeow', 'telegram_bot')),
  ativo               boolean NOT NULL DEFAULT false,
  remetente           text NOT NULL DEFAULT '',          -- número, bot ou identificador de quem envia
  credenciais_cifradas bytea,
  limite_por_minuto   int NOT NULL DEFAULT 20 CHECK (limite_por_minuto BETWEEN 1 AND 600),
  criado_por_nome     text NOT NULL DEFAULT '',
  criado_em           timestamptz NOT NULL DEFAULT now(),
  atualizado_em       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, tipo)
);

-- Consentimento por contato e canal. Só se acrescenta (histórico de quem, quando, canal e origem); o estado atual é o
-- registro mais novo do contato. Revogar é um novo registro, nunca um UPDATE.
CREATE TABLE msg_consentimentos (
  id                  uuid PRIMARY KEY,                  -- UUID v7: a ordem do id acompanha o tempo
  tenant_id           uuid NOT NULL REFERENCES tenants(id),
  canal_tipo          text NOT NULL CHECK (canal_tipo IN ('whatsapp', 'telegram')),
  contato             text NOT NULL,                     -- telefone só com dígitos (55 + DDD + número) ou id do Telegram
  situacao            text NOT NULL CHECK (situacao IN ('concedido', 'revogado')),
  origem              text NOT NULL CHECK (origem IN ('manual', 'formulario', 'resposta_do_contato', 'importacao', 'api')),
  pessoa_id           uuid REFERENCES pessoas(id),
  observacao          text NOT NULL DEFAULT '',
  registrado_por_id   uuid,
  registrado_por_nome text NOT NULL DEFAULT '',
  registrado_em       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX msg_consentimentos_contato_idx ON msg_consentimentos (tenant_id, canal_tipo, contato, registrado_em DESC, id DESC);

-- Fila de saída. Estados: pendente → em_andamento → enviada → entregue | lida; falha passageira volta a pendente com
-- espera crescente; passou do limite de tentativas ou erro definitivo = morta (caixa dos mortos); sem consentimento = bloqueada.
CREATE TABLE msg_outbox (
  id                 uuid PRIMARY KEY,
  tenant_id          uuid NOT NULL REFERENCES tenants(id),
  canal_id           uuid NOT NULL REFERENCES msg_canais(id),
  canal_tipo         text NOT NULL CHECK (canal_tipo IN ('whatsapp', 'telegram')),
  finalidade         text NOT NULL DEFAULT 'cliente' CHECK (finalidade IN ('cliente', 'equipe')), -- «cliente» exige consentimento
  tipo_mensagem      text NOT NULL CHECK (tipo_mensagem IN ('texto', 'documento', 'imagem')),
  destino            text NOT NULL,
  texto              text NOT NULL DEFAULT '',
  arquivo_ref        text NOT NULL DEFAULT '',          -- chave do arquivo no armazenamento (documento ou imagem)
  arquivo_nome       text NOT NULL DEFAULT '',
  arquivo_tipo       text NOT NULL DEFAULT '',
  chave_idempotencia text NOT NULL,
  origem             text NOT NULL DEFAULT '',          -- quem pediu: situacao, cobranca, manual...
  origem_id          uuid,
  estado             text NOT NULL DEFAULT 'pendente' CHECK (estado IN ('pendente', 'em_andamento', 'enviada', 'entregue', 'lida', 'morta', 'bloqueada')),
  tentativas         int NOT NULL DEFAULT 0,
  max_tentativas     int NOT NULL DEFAULT 6,
  proxima_em         timestamptz NOT NULL DEFAULT now(),
  reservado_ate      timestamptz,
  reserva_token      uuid,                              -- dono da reserva atual: só ele grava o resultado
  enviando_desde     timestamptz,                       -- marca antes de chamar o provedor; presente numa nova reserva = a tentativa anterior pode ter enviado
  slot_em            timestamptz,                       -- quando a mensagem ocupou um lugar no limite por minuto do canal
  id_externo         text,                              -- id da mensagem no provedor (casa os retornos de status)
  erro               text NOT NULL DEFAULT '',
  criado_por_nome    text NOT NULL DEFAULT '',
  criado_em          timestamptz NOT NULL DEFAULT now(),
  enviado_em         timestamptz,
  entregue_em        timestamptz,
  atualizado_em      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, chave_idempotencia)
);
CREATE INDEX msg_outbox_fila_idx ON msg_outbox (proxima_em) WHERE estado IN ('pendente', 'em_andamento');
CREATE INDEX msg_outbox_lista_idx ON msg_outbox (tenant_id, criado_em DESC, id DESC);
CREATE INDEX msg_outbox_externo_idx ON msg_outbox (tenant_id, id_externo) WHERE id_externo IS NOT NULL;
CREATE INDEX msg_outbox_limite_idx ON msg_outbox (canal_id, slot_em DESC) WHERE slot_em IS NOT NULL;

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['msg_canais','msg_consentimentos','msg_outbox'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

GRANT SELECT, INSERT, UPDATE, DELETE ON msg_canais, msg_outbox TO nitrous_app;
GRANT SELECT, INSERT ON msg_consentimentos TO nitrous_app;
REVOKE UPDATE, DELETE ON msg_consentimentos FROM nitrous_app; -- o histórico só acrescenta

SELECT app_fk_tenant();

-- O envio roda em segundo plano, entre empresas (nitrous_sys): só reserva as mensagens vencidas. O resto do
-- trabalho (ler o canal, enviar, gravar o resultado) roda dentro da empresa, com RLS.
-- Só colunas de controle: o texto, o destino e o erro da mensagem ficam fora do alcance do papel entre empresas.
GRANT SELECT (id, tenant_id, estado, proxima_em, reservado_ate, tentativas, atualizado_em, reserva_token) ON msg_outbox TO nitrous_sys;
GRANT UPDATE (estado, tentativas, reservado_ate, atualizado_em, reserva_token) ON msg_outbox TO nitrous_sys;
CREATE POLICY sys_ler ON msg_outbox FOR SELECT TO nitrous_sys USING (true);
CREATE POLICY sys_reservar ON msg_outbox FOR UPDATE TO nitrous_sys USING (true) WITH CHECK (true);

-- +goose Down
DROP TABLE msg_outbox, msg_consentimentos, msg_canais;
