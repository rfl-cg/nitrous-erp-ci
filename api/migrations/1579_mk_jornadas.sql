-- CRM-G13: jornadas por gatilho (aniversário, pós-venda, reativação) sobre o motor de promoções por e-mail (MK).
-- Uma jornada não tem fila nem agendador próprios: `mk_jornadas` guarda a regra (gatilho, dias, silêncio, promoção-modelo) e a rotina única
-- (jobs.Periodica) cria, a cada dia com clientes no gatilho, uma promoção filha em `mk_campanhas` (coluna jornada_id) já na fila `mk_envios`;
-- consentimento, bloqueios, janela das 8h às 20h, cota e «envio real desligado» são os do MK.
-- `mk_jornada_disparos` é o registro de idempotência: (jornada, cliente, ocorrência) é único, então repetir a rotina nunca manda duas vezes.
-- +goose Up
CREATE TABLE mk_jornadas (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  nome text NOT NULL CHECK (char_length(nome) BETWEEN 1 AND 100),
  gatilho text NOT NULL CHECK (gatilho IN ('aniversario','pos_venda','reativacao')),
  dias integer NOT NULL DEFAULT 0 CHECK (dias BETWEEN 0 AND 3650),
  CHECK ((gatilho = 'aniversario' AND dias = 0) OR (gatilho <> 'aniversario' AND dias >= 1)),
  campanha_modelo_id uuid NOT NULL REFERENCES mk_campanhas(id),
  silencio_dias integer NOT NULL DEFAULT 7 CHECK (silencio_dias BETWEEN 0 AND 365),
  ativa boolean NOT NULL DEFAULT false,
  ativada_em timestamptz,
  ultimo_dia date,
  ultima_rodada_em timestamptz,
  ultimo_erro text NOT NULL DEFAULT '',
  criado_por uuid REFERENCES users(id),
  criado_em timestamptz NOT NULL DEFAULT now(),
  versao integer NOT NULL DEFAULT 1
);
CREATE INDEX mk_jornadas_modelo_idx ON mk_jornadas (tenant_id, campanha_modelo_id);
CREATE INDEX mk_jornadas_criado_por_idx ON mk_jornadas (tenant_id, criado_por);
ALTER TABLE mk_jornadas ENABLE ROW LEVEL SECURITY;
ALTER TABLE mk_jornadas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mk_jornadas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- A promoção filha de cada rodada aponta para a jornada; a lista de promoções esconde essas (jornada_id IS NULL).
ALTER TABLE mk_campanhas ADD COLUMN jornada_id uuid REFERENCES mk_jornadas(id);
CREATE INDEX mk_campanhas_jornada_idx ON mk_campanhas (tenant_id, jornada_id);

CREATE TABLE mk_jornada_disparos (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  jornada_id uuid NOT NULL REFERENCES mk_jornadas(id),
  cliente_id uuid NOT NULL REFERENCES pessoas(id) ON DELETE CASCADE,
  ocorrencia text NOT NULL CHECK (char_length(ocorrencia) BETWEEN 1 AND 80), -- aniversario: o ano; pos_venda: o pedido; reativacao: a data da última compra
  campanha_id uuid NOT NULL REFERENCES mk_campanhas(id),
  disparado_em timestamptz NOT NULL DEFAULT now(),
  UNIQUE (jornada_id, cliente_id, ocorrencia)
);
CREATE INDEX mk_jornada_disparos_jornada_idx ON mk_jornada_disparos (tenant_id, jornada_id);
CREATE INDEX mk_jornada_disparos_cliente_idx ON mk_jornada_disparos (tenant_id, cliente_id, disparado_em DESC);
CREATE INDEX mk_jornada_disparos_campanha_idx ON mk_jornada_disparos (tenant_id, campanha_id);
ALTER TABLE mk_jornada_disparos ENABLE ROW LEVEL SECURITY;
ALTER TABLE mk_jornada_disparos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mk_jornada_disparos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- Empresas com jornada ativa que ainda não rodaram hoje (dia de Brasília). A rotina usa o papel nitrous_sys só para isto e lê cada empresa
-- em transação normal, sob RLS.
-- +goose StatementBegin
CREATE FUNCTION app_mk_jornadas_pendentes(agora timestamptz) RETURNS TABLE (tenant_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT DISTINCT j.tenant_id FROM mk_jornadas j
  WHERE j.ativa AND j.ultimo_dia IS DISTINCT FROM (agora AT TIME ZONE 'America/Sao_Paulo')::date
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_mk_jornadas_pendentes(timestamptz) FROM PUBLIC;
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_sys') THEN
    GRANT EXECUTE ON FUNCTION app_mk_jornadas_pendentes(timestamptz) TO nitrous_sys;
  END IF;
END $$;
-- +goose StatementEnd

SELECT app_fk_tenant();

-- +goose Down
DROP FUNCTION app_mk_jornadas_pendentes(timestamptz);
DROP TABLE mk_jornada_disparos;
ALTER TABLE mk_campanhas DROP COLUMN jornada_id;
DROP TABLE mk_jornadas;
