-- IA-03: resumo diário automático no sino e por e-mail. Os números vêm de consultas do sistema, filtradas pela permissão e pelas lojas de cada
-- pessoa; a IA só escreve as frases. `ia_resumo_config` é a regra da empresa; `ia_resumo_destinatarios` quem recebe por e-mail; `ia_resumos`
-- guarda o resumo de cada pessoa por dia (UNIQUE: repetir o job, ou rodar em duas instâncias, nunca duplica); `ia_resumo_textos` guarda o texto
-- redigido por empresa e dia para cada conjunto de dados igual (uma chamada de IA por «visão», não por pessoa).
-- A função app_ia_resumos_pendentes devolve só as empresas cujo horário chegou: o job usa o papel nitrous_sys apenas para isso e depois lê cada
-- empresa em transação normal, sob RLS.
-- +goose Up
CREATE TABLE ia_resumo_config (
  tenant_id     uuid PRIMARY KEY DEFAULT app_tenant() REFERENCES tenants(id),
  ativo         boolean NOT NULL DEFAULT false,
  hora          time NOT NULL DEFAULT '07:30',
  dias_semana   smallint[] NOT NULL DEFAULT '{1,2,3,4,5}' CHECK (dias_semana <@ ARRAY[1,2,3,4,5,6,7]::smallint[]), -- 1 = segunda ... 7 = domingo
  tipos         text[] NOT NULL DEFAULT '{receber,pagar,estoque,notas,certificado,vendas,inativos}',
  canal_sino    boolean NOT NULL DEFAULT true,
  canal_email   boolean NOT NULL DEFAULT true,
  ultimo_dia    date,                       -- último dia em que a rodada da empresa terminou
  tentativas    smallint NOT NULL DEFAULT 0, -- falhas da rodada de hoje (3 e a empresa desiste até amanhã)
  proxima_em    timestamptz,                -- nova tentativa depois de uma falha
  atualizado_em timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE ia_resumo_config ENABLE ROW LEVEL SECURITY;
ALTER TABLE ia_resumo_config FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON ia_resumo_config USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

CREATE TABLE ia_resumo_destinatarios (
  tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  user_id   uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  PRIMARY KEY (user_id)
);
ALTER TABLE ia_resumo_destinatarios ENABLE ROW LEVEL SECURITY;
ALTER TABLE ia_resumo_destinatarios FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON ia_resumo_destinatarios USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

CREATE TABLE ia_resumos (
  id                uuid PRIMARY KEY,
  tenant_id         uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  dia               date NOT NULL,
  usuario_id        uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  previa            boolean NOT NULL DEFAULT false, -- «enviar uma prévia agora»: não conta como o resumo do dia
  conteudo          jsonb NOT NULL,
  com_ia            boolean NOT NULL DEFAULT false, -- o texto foi escrito pela IA (senão, frases fixas)
  email_pedido      boolean NOT NULL DEFAULT false,
  email_tentativas  smallint NOT NULL DEFAULT 0,
  email_reservado_em timestamptz,
  enviado_email_em  timestamptz,
  gerado_em         timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX ia_resumos_dia_uq ON ia_resumos (tenant_id, dia, usuario_id) WHERE NOT previa;
CREATE INDEX ia_resumos_usuario ON ia_resumos (tenant_id, usuario_id, gerado_em DESC);
CREATE INDEX ia_resumos_email ON ia_resumos (tenant_id, dia) WHERE email_pedido AND enviado_email_em IS NULL;
ALTER TABLE ia_resumos ENABLE ROW LEVEL SECURITY;
ALTER TABLE ia_resumos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON ia_resumos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

CREATE TABLE ia_resumo_textos (
  tenant_id  uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  dia        date NOT NULL,
  chave      text NOT NULL, -- hash dos dados da visão: dados iguais, um texto só
  texto      jsonb NOT NULL,
  com_ia     boolean NOT NULL,
  gerado_em  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, dia, chave)
);
ALTER TABLE ia_resumo_textos ENABLE ROW LEVEL SECURITY;
ALTER TABLE ia_resumo_textos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON ia_resumo_textos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- Empresas cujo resumo está na hora (fuso de São Paulo), ainda não terminou hoje e cabe na janela de 6 h depois do horário.
-- +goose StatementBegin
CREATE FUNCTION app_ia_resumos_pendentes(agora timestamptz) RETURNS TABLE (tenant_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT c.tenant_id FROM ia_resumo_config c
  WHERE c.ativo
    AND c.ultimo_dia IS DISTINCT FROM (agora AT TIME ZONE 'America/Sao_Paulo')::date
    AND extract(isodow FROM agora AT TIME ZONE 'America/Sao_Paulo')::int = ANY (c.dias_semana::int[])
    AND (agora AT TIME ZONE 'America/Sao_Paulo') >= (agora AT TIME ZONE 'America/Sao_Paulo')::date + c.hora
    AND (agora AT TIME ZONE 'America/Sao_Paulo') <  (agora AT TIME ZONE 'America/Sao_Paulo')::date + c.hora + interval '6 hours'
    AND (c.proxima_em IS NULL OR c.proxima_em <= agora)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_ia_resumos_pendentes(timestamptz) FROM PUBLIC;
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_sys') THEN
    GRANT EXECUTE ON FUNCTION app_ia_resumos_pendentes(timestamptz) TO nitrous_sys;
  END IF;
END $$;
-- +goose StatementEnd

SELECT app_fk_tenant();

-- +goose Down
DROP FUNCTION app_ia_resumos_pendentes(timestamptz);
DROP TABLE ia_resumo_textos, ia_resumos, ia_resumo_destinatarios, ia_resumo_config;
