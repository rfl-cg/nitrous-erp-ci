-- CT-02 / CT-03 / CT-04: resumo por competência (a carteira do contador lê só isto), e as gerações de arquivo.
-- A empresa mantém contab_competencias (a carteira não varre notas de ninguém); contab_carteira é a única porta entre empresas.
-- +goose Up
CREATE TABLE contab_competencias (
  tenant_id            uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  competencia          date NOT NULL,
  notas_saida          integer NOT NULL DEFAULT 0,
  notas_entrada        integer NOT NULL DEFAULT 0,
  xml_status           text NOT NULL DEFAULT 'pendente' CHECK (xml_status IN ('pendente', 'pronto', 'sem_notas')),
  sped_icms_status     text NOT NULL DEFAULT 'pendente' CHECK (sped_icms_status IN ('pendente', 'gerado', 'bloqueado')),
  pendencias_abertas   integer NOT NULL DEFAULT 0,
  periodo_fechado      boolean NOT NULL DEFAULT false,
  atualizado_em        timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, competencia)
);
ALTER TABLE contab_competencias ENABLE ROW LEVEL SECURITY;
ALTER TABLE contab_competencias FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON contab_competencias USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

CREATE TABLE contab_geracoes (
  id             uuid PRIMARY KEY,
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  tipo           text NOT NULL CHECK (tipo IN ('exportacao_generica', 'sped_icms_ipi')),
  competencia    date NOT NULL,
  loja_id        uuid,
  versao_leiaute text NOT NULL DEFAULT '',
  nome_arquivo   text NOT NULL,
  arquivo        text NOT NULL DEFAULT '',
  sha256         text NOT NULL DEFAULT '',
  bytes          bigint NOT NULL DEFAULT 0,
  pendencias     jsonb NOT NULL DEFAULT '[]',
  resumo         jsonb NOT NULL DEFAULT '{}',
  ator_tipo      text NOT NULL DEFAULT '',
  ator_nome      text NOT NULL DEFAULT '',
  validado_pva   boolean NOT NULL DEFAULT false,
  recibo         text NOT NULL DEFAULT '',
  created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX contab_geracoes_idx ON contab_geracoes (tenant_id, competencia, created_at DESC);
ALTER TABLE contab_geracoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE contab_geracoes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON contab_geracoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- Carteira: só as empresas com vínculo CONECTADO daquele contador, e só estas colunas (nome, CNPJ da primeira loja, regime
-- e o resumo do mês). O contador de quem chama vem do token verificado; o papel nitrous_sys é o único com EXECUTE.
-- +goose StatementBegin
CREATE FUNCTION contab_carteira(p_contador uuid, p_competencia date)
RETURNS TABLE (tenant_id uuid, empresa text, cnpj text, regime smallint, escopos text[], aceito_em timestamptz,
  notas_saida integer, notas_entrada integer, xml_status text, sped_icms_status text, pendencias_abertas integer, periodo_fechado boolean, atualizado_em timestamptz)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  RETURN QUERY SELECT v.tenant_id, t.nome,
      coalesce((SELECT l.cnpj FROM lojas l WHERE l.tenant_id = v.tenant_id AND l.ativo ORDER BY l.created_at LIMIT 1), ''),
      coalesce((SELECT f.crt FROM fiscal_lojas f WHERE f.tenant_id = v.tenant_id ORDER BY f.crt DESC LIMIT 1), 0::smallint),
      v.escopos, v.aceito_em,
      coalesce(c.notas_saida, 0), coalesce(c.notas_entrada, 0), coalesce(c.xml_status, 'pendente'), coalesce(c.sped_icms_status, 'pendente'),
      coalesce(c.pendencias_abertas, 0), coalesce(c.periodo_fechado, false), c.atualizado_em
    FROM contab_vinculos v
    JOIN tenants t ON t.id = v.tenant_id
    LEFT JOIN contab_competencias c ON c.tenant_id = v.tenant_id AND c.competencia = p_competencia
    WHERE v.contador_id = p_contador AND v.status = 'conectado'
    ORDER BY t.nome;
END $$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION contab_carteira(uuid, date) FROM PUBLIC;
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_sys') THEN
    GRANT EXECUTE ON FUNCTION contab_carteira(uuid, date) TO nitrous_sys;
  END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION contab_carteira(uuid, date);
DROP TABLE contab_geracoes;
DROP TABLE contab_competencias;
