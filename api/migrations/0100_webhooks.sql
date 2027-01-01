-- W-03: webhooks de saída. A empresa cadastra um endereço HTTPS e os tipos de evento do catálogo (W-01); o consumidor
-- «webhooks» do despachante envia cada evento assinado (HMAC-SHA256) e guarda o histórico da entrega.
-- O segredo é cifrado no cofre (NITROUS_FISCAL_KEY) e só aparece uma vez, na criação e ao girar.

-- +goose Up
CREATE TABLE webhooks (
  id                      uuid PRIMARY KEY,
  tenant_id               uuid NOT NULL REFERENCES tenants(id),
  nome                    text NOT NULL,
  url                     text NOT NULL,
  loja_id                 uuid REFERENCES lojas(id),        -- nulo: eventos de todas as lojas
  versao                  int NOT NULL DEFAULT 1,           -- versão do formato da carga que esta assinatura recebe
  eventos                 text[] NOT NULL,                  -- tipos exatos (nota.autorizada), grupos (nota.*) ou * (todos)
  ativo                   boolean NOT NULL DEFAULT true,    -- falso: pausado ou desligado
  desligado_auto_em       timestamptz,                      -- o sistema desligou depois de muitas falhas; religar é manual
  desligado_motivo        text,
  segredo_cifrado         bytea NOT NULL,
  segredo_dica            text NOT NULL DEFAULT '',         -- os 4 últimos caracteres, só para reconhecer o segredo na tela
  segredo_anterior_cifrado bytea,                           -- depois de girar, o antigo continua valendo até segredo_anterior_ate
  segredo_anterior_ate    timestamptz,
  segredo_girado_em       timestamptz,
  falhas_seguidas         int NOT NULL DEFAULT 0,           -- entregas desistidas desde o último sucesso
  primeira_falha_em       timestamptz,                      -- início da sequência de falhas (sem sucesso desde então)
  ultimo_sucesso_em       timestamptz,
  ultima_entrega_em       timestamptz,
  criado_por_id           uuid,
  criado_por_nome         text NOT NULL DEFAULT '',
  criado_em               timestamptz NOT NULL DEFAULT now(),
  atualizado_em           timestamptz NOT NULL DEFAULT now(),
  CHECK (url ~ '^https?://'),
  CHECK (cardinality(eventos) > 0)
);
CREATE INDEX webhooks_tenant_idx ON webhooks (tenant_id, criado_em DESC);

-- Uma linha por evento e webhook (idempotência da entrega): o histórico mostra a última tentativa e quantas houve.
-- evento_id vazio = «Enviar teste» (não passa pela base de eventos). A linha acompanha o evento: sai junto no expurgo.
CREATE TABLE webhook_entregas (
  id                  uuid PRIMARY KEY,
  tenant_id           uuid NOT NULL REFERENCES tenants(id),
  webhook_id          uuid NOT NULL REFERENCES webhooks(id) ON DELETE CASCADE,
  evento_id           uuid REFERENCES eventos(id) ON DELETE CASCADE,
  evento_tipo         text NOT NULL,
  estado              text NOT NULL DEFAULT 'pendente' CHECK (estado IN ('pendente', 'entregue', 'falhou', 'cancelada')),
  tentativas          int NOT NULL DEFAULT 0,
  resposta_status     int,                                  -- código HTTP da última tentativa (vazio: sem resposta)
  latencia_ms         int,
  resposta_trecho     text,                                 -- começo da resposta, truncado
  erro                text,
  corpo               text NOT NULL DEFAULT '',             -- o envelope enviado (sem o segredo)
  teste               boolean NOT NULL DEFAULT false,
  proxima_em          timestamptz,
  ultima_tentativa_em timestamptz,
  criado_em           timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX webhook_entregas_evento_uq ON webhook_entregas (webhook_id, evento_id) WHERE evento_id IS NOT NULL;
CREATE INDEX webhook_entregas_lista_idx ON webhook_entregas (tenant_id, webhook_id, criado_em DESC);
CREATE INDEX webhook_entregas_falhas_idx ON webhook_entregas (tenant_id, webhook_id, criado_em DESC) WHERE estado IN ('falhou', 'cancelada');

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['webhooks','webhook_entregas'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

GRANT SELECT, INSERT, UPDATE, DELETE ON webhooks, webhook_entregas TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE webhook_entregas, webhooks;
