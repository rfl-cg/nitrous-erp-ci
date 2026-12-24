-- CH-IA: respostas automáticas de IA às mensagens de WhatsApp dos clientes, dentro da caixa de conversas da empresa (docs/modulos/mensageria.md, seção CH-IA).
-- Configuração por empresa (desligada por padrão), estado da IA em cada conversa («precisa de atendente») e o registro das decisões da IA
-- (só códigos e contagens: nunca o texto do cliente). O gasto passa pelo mesmo razão e teto diário do Assistente (ia_gastos), com a origem «atendimento».

-- +goose Up
ALTER TABLE ia_gastos DROP CONSTRAINT ia_gastos_origem_check;
ALTER TABLE ia_gastos ADD CONSTRAINT ia_gastos_origem_check CHECK (origem IN ('assistente', 'voz', 'resumo', 'monitor', 'fachada', 'atendimento'));

CREATE TABLE ia_atendimento_config (
  tenant_id            uuid PRIMARY KEY DEFAULT app_tenant() REFERENCES tenants(id),
  ligado               boolean NOT NULL DEFAULT false,
  horario_inicio       time,                                         -- janela das respostas automáticas (horário de Brasília); os dois vazios = o dia todo
  horario_fim          time,
  dias_semana          smallint[] NOT NULL DEFAULT '{1,2,3,4,5,6,7}', -- 1 = segunda … 7 = domingo
  tom                  text NOT NULL DEFAULT 'amigavel' CHECK (tom IN ('amigavel', 'formal', 'objetivo')),
  max_respostas_dia    int NOT NULL DEFAULT 8 CHECK (max_respostas_dia BETWEEN 1 AND 50), -- por conversa, por dia
  teto_diario_microusd bigint NOT NULL DEFAULT 500000 CHECK (teto_diario_microusd BETWEEN 0 AND 100000000), -- só das respostas automáticas (US$ 0,50), dentro do teto geral da empresa
  loja_id              uuid REFERENCES lojas(id),                    -- loja cujo preço, estoque e endereço a IA informa; vazio = a primeira loja ativa
  horario_loja         text NOT NULL DEFAULT '' CHECK (length(horario_loja) <= 300), -- «Seg a sex 8h às 18h»: texto livre que a IA repete ao cliente
  atualizado_por       text NOT NULL DEFAULT '',
  atualizado_em        timestamptz NOT NULL DEFAULT now(),
  CHECK ((horario_inicio IS NULL) = (horario_fim IS NULL))
);

ALTER TABLE msg_conversas
  ADD COLUMN ia_estado    text NOT NULL DEFAULT 'auto' CHECK (ia_estado IN ('auto', 'precisa_atendente', 'humano')),
  ADD COLUMN ia_motivo    text NOT NULL DEFAULT '' CHECK (length(ia_motivo) <= 40),
  ADD COLUMN ia_estado_em timestamptz NOT NULL DEFAULT now();
CREATE INDEX msg_conversas_precisa_idx ON msg_conversas (tenant_id, ultima_em DESC) WHERE ia_estado = 'precisa_atendente';

CREATE TABLE msg_ia_decisoes (
  id              uuid PRIMARY KEY,                                  -- UUID v7
  tenant_id       uuid NOT NULL REFERENCES tenants(id),
  conversa_id     uuid NOT NULL REFERENCES msg_conversas(id),
  entrada_msg_id  uuid NOT NULL REFERENCES msg_conversa_msgs(id),    -- a mensagem do cliente que originou a decisão (uma decisão por mensagem)
  decisao         text NOT NULL CHECK (decisao IN ('processando', 'respondeu', 'encaminhou', 'ignorou')),
  motivo          text NOT NULL DEFAULT '' CHECK (length(motivo) <= 40),
  ferramentas     text[] NOT NULL DEFAULT '{}',
  tokens_entrada  int NOT NULL DEFAULT 0,
  tokens_saida    int NOT NULL DEFAULT 0,
  custo_microusd  bigint NOT NULL DEFAULT 0,
  outbox_id       uuid REFERENCES msg_outbox(id),
  criado_em       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, entrada_msg_id)
);
CREATE INDEX msg_ia_decisoes_conversa_idx ON msg_ia_decisoes (conversa_id, criado_em DESC);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['ia_atendimento_config', 'msg_ia_decisoes'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

GRANT SELECT, INSERT, UPDATE, DELETE ON ia_atendimento_config, msg_ia_decisoes TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE msg_ia_decisoes, ia_atendimento_config;
DROP INDEX msg_conversas_precisa_idx;
ALTER TABLE msg_conversas DROP COLUMN ia_estado, DROP COLUMN ia_motivo, DROP COLUMN ia_estado_em;
DELETE FROM ia_gastos WHERE origem = 'atendimento';
ALTER TABLE ia_gastos DROP CONSTRAINT ia_gastos_origem_check;
ALTER TABLE ia_gastos ADD CONSTRAINT ia_gastos_origem_check CHECK (origem IN ('assistente', 'voz', 'resumo', 'monitor', 'fachada'));
