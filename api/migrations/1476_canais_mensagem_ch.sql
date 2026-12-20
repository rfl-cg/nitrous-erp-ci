-- CH (canais de mensagem sobre a base V-04, provedor Evolution API): cada empresa conecta o PRÓPRIO número (uma instância da
-- Evolution por empresa, nome gerado pelo servidor), então a mensagem que chega é roteada pela instância e nunca se mistura entre
-- empresas. Acrescenta: instância e regras do canal (silêncio da noite, tetos por dia e por contato, lembrete de cobrança),
-- modelos de texto, caixa de conversas (entrada e saída) e a finalidade «resposta» (resposta dentro da janela de 24 h).
-- Plano: docs/modulos/mensageria.md (seção CH).

-- +goose Up
ALTER TABLE msg_canais DROP CONSTRAINT msg_canais_provedor_check;
ALTER TABLE msg_canais ADD CONSTRAINT msg_canais_provedor_check CHECK (provedor IN ('fake', 'whatsmeow', 'telegram_bot', 'evolution'));
ALTER TABLE msg_canais
  ADD COLUMN instancia              text,                                            -- nome da instância na Evolution; só o servidor escolhe
  ADD COLUMN silencio_inicio        time,                                            -- horário de silêncio (cliente): sem envio entre início e fim
  ADD COLUMN silencio_fim           time,
  ADD COLUMN limite_por_dia         int NOT NULL DEFAULT 300 CHECK (limite_por_dia BETWEEN 1 AND 5000),
  ADD COLUMN limite_por_contato_dia int NOT NULL DEFAULT 3 CHECK (limite_por_contato_dia BETWEEN 1 AND 50),
  ADD COLUMN cobranca_ativa         boolean NOT NULL DEFAULT false;                  -- a régua de cobrança também manda WhatsApp
CREATE UNIQUE INDEX msg_canais_instancia_uq ON msg_canais (instancia) WHERE instancia IS NOT NULL;

ALTER TABLE msg_outbox DROP CONSTRAINT msg_outbox_finalidade_check;
ALTER TABLE msg_outbox ADD CONSTRAINT msg_outbox_finalidade_check CHECK (finalidade IN ('cliente', 'equipe', 'resposta'));
CREATE INDEX msg_outbox_contato_idx ON msg_outbox (tenant_id, canal_tipo, destino, slot_em DESC) WHERE slot_em IS NOT NULL;

-- Modelos de texto por finalidade (um por tipo e empresa; sem linha vale o modelo padrão do sistema).
CREATE TABLE msg_modelos (
  id              uuid PRIMARY KEY,
  tenant_id       uuid NOT NULL REFERENCES tenants(id),
  tipo            text NOT NULL CHECK (tipo IN ('pedido', 'orcamento', 'cobranca', 'situacao')),
  texto           text NOT NULL CHECK (length(texto) BETWEEN 1 AND 1500),
  atualizado_por  text NOT NULL DEFAULT '',
  atualizado_em   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, tipo)
);

-- Caixa de conversas: uma por canal e contato.
CREATE TABLE msg_conversas (
  id                 uuid PRIMARY KEY,
  tenant_id          uuid NOT NULL REFERENCES tenants(id),
  canal_id           uuid NOT NULL REFERENCES msg_canais(id),
  contato            text NOT NULL,                        -- só dígitos, com o 55
  nome               text NOT NULL DEFAULT '',             -- nome do cadastro, ou o que o WhatsApp informou
  pessoa_id          uuid REFERENCES pessoas(id),
  previa             text NOT NULL DEFAULT '',
  nao_lidas          int NOT NULL DEFAULT 0 CHECK (nao_lidas >= 0),
  ultima_entrada_em  timestamptz,                          -- última mensagem do contato: abre a janela de 24 h para resposta
  ultima_em          timestamptz NOT NULL DEFAULT now(),
  arquivada          boolean NOT NULL DEFAULT false,
  criado_em          timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, canal_id, contato)
);
CREATE INDEX msg_conversas_lista_idx ON msg_conversas (tenant_id, arquivada, ultima_em DESC, id DESC);

CREATE TABLE msg_conversa_msgs (
  id           uuid PRIMARY KEY,                           -- UUID v7
  tenant_id    uuid NOT NULL REFERENCES tenants(id),
  conversa_id  uuid NOT NULL REFERENCES msg_conversas(id),
  direcao      text NOT NULL CHECK (direcao IN ('entrada', 'saida')),
  tipo         text NOT NULL DEFAULT 'texto' CHECK (tipo IN ('texto', 'documento', 'imagem', 'outro')),
  texto        text NOT NULL DEFAULT '',
  id_externo   text,                                       -- id no WhatsApp: deduplica a entrega repetida do webhook
  outbox_id    uuid REFERENCES msg_outbox(id) ON DELETE SET NULL, -- o histórico fica se a linha da fila for apagada
  autor_nome   text NOT NULL DEFAULT '',
  criado_em    timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX msg_conversa_msgs_externo_uq ON msg_conversa_msgs (tenant_id, id_externo) WHERE direcao = 'entrada' AND id_externo IS NOT NULL;
CREATE INDEX msg_conversa_msgs_lista_idx ON msg_conversa_msgs (conversa_id, criado_em DESC, id DESC);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['msg_modelos','msg_conversas','msg_conversa_msgs'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

GRANT SELECT, INSERT, UPDATE, DELETE ON msg_modelos, msg_conversas, msg_conversa_msgs TO nitrous_app;

SELECT app_fk_tenant();

-- O webhook da Evolution chega sem empresa: o nome da instância (gerado pelo servidor, único no sistema) diz de quem é.
-- nitrous_sys só enxerga as colunas necessárias para achar a empresa, e só dos canais que têm instância.
GRANT SELECT (id, tenant_id, instancia, provedor, ativo) ON msg_canais TO nitrous_sys;
CREATE POLICY sys_instancia ON msg_canais FOR SELECT TO nitrous_sys USING (instancia IS NOT NULL);

-- +goose Down
DROP POLICY sys_instancia ON msg_canais;
DROP TABLE msg_conversa_msgs, msg_conversas, msg_modelos;
DROP INDEX msg_outbox_contato_idx;
ALTER TABLE msg_outbox DROP CONSTRAINT msg_outbox_finalidade_check;
ALTER TABLE msg_outbox ADD CONSTRAINT msg_outbox_finalidade_check CHECK (finalidade IN ('cliente', 'equipe'));
DROP INDEX msg_canais_instancia_uq;
ALTER TABLE msg_canais DROP COLUMN instancia, DROP COLUMN silencio_inicio, DROP COLUMN silencio_fim, DROP COLUMN limite_por_dia, DROP COLUMN limite_por_contato_dia, DROP COLUMN cobranca_ativa;
ALTER TABLE msg_canais DROP CONSTRAINT msg_canais_provedor_check;
ALTER TABLE msg_canais ADD CONSTRAINT msg_canais_provedor_check CHECK (provedor IN ('fake', 'whatsmeow', 'telegram_bot'));
