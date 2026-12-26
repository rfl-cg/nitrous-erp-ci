-- S-09: alertas de segurança para quem administra a empresa (tentativa de invasão, entrada de aparelho novo, mudança de
-- permissão e de acesso, varredura de rotas). O alerta fica 90 dias (LGPD); o IP guardado já vem mascarado (só a rede).
-- Entrega: o alerta nasce na mesma transação do fato e publica o evento «seguranca.alerta», que o sino e o e-mail consomem
-- em segundo plano (login e demais rotas nunca esperam o envio). Um alerta por (tipo, chave, janela): sem enxurrada.

-- +goose Up
CREATE TABLE seguranca_alertas (
  id            uuid PRIMARY KEY,
  tenant_id     uuid NOT NULL REFERENCES tenants(id),
  tipo          text NOT NULL,
  severidade    text NOT NULL CHECK (severidade IN ('alta', 'media', 'baixa')),
  titulo        text NOT NULL,
  texto         text NOT NULL DEFAULT '',
  detalhe       jsonb NOT NULL DEFAULT '{}', -- só fatos (nunca senha, token ou chave)
  ip_mascarado  text NOT NULL DEFAULT '',
  user_id       uuid, -- a conta envolvida; sem FK de propósito (o alerta sobrevive à conta apagada)
  ator_nome     text NOT NULL DEFAULT '',
  chave         text NOT NULL,
  janela        bigint NOT NULL,
  destinatarios uuid[] NOT NULL DEFAULT '{}', -- quem foi avisado (a escolha da empresa na hora do fato)
  ocorrido_em   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, tipo, chave, janela)
);
CREATE INDEX seguranca_alertas_lista_idx ON seguranca_alertas (tenant_id, ocorrido_em DESC);
CREATE INDEX seguranca_alertas_expurgo_idx ON seguranca_alertas (ocorrido_em);

-- Escolha da empresa: o que avisar e quem recebe. Sem linha = tudo ligado, para todos que administram.
CREATE TABLE seguranca_config (
  tenant_id     uuid PRIMARY KEY REFERENCES tenants(id),
  desligados    text[] NOT NULL DEFAULT '{}', -- tipos de alerta desligados
  destinatarios uuid[], -- nulo: todos os administradores (config.grupos)
  sino          boolean NOT NULL DEFAULT true,
  email         boolean NOT NULL DEFAULT true,
  updated_at    timestamptz NOT NULL DEFAULT now(),
  updated_by    uuid
);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['seguranca_alertas', 'seguranca_config'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

GRANT SELECT, INSERT, UPDATE, DELETE ON seguranca_alertas, seguranca_config TO nitrous_app;

-- Expurgo (nitrous_sys, entre empresas): só lê id e data e apaga o que passou de 90 dias.
GRANT SELECT (id, ocorrido_em), DELETE ON seguranca_alertas TO nitrous_sys;
CREATE POLICY sys_ler ON seguranca_alertas FOR SELECT TO nitrous_sys USING (true);
CREATE POLICY sys_expurgar ON seguranca_alertas FOR DELETE TO nitrous_sys USING (true);

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE seguranca_config, seguranca_alertas;
