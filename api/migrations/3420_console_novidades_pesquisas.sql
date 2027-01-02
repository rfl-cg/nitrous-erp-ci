-- CD-37 (pacote 73C): novidades e pesquisa de satisfação dentro do ERP. Nada sai por e-mail.
-- As três tabelas plataforma_* são da PLATAFORMA (sem tenant_id, só o nitrous_sys): a empresa lê e grava apenas pelas funções
-- SECURITY DEFINER do fim deste arquivo, que usam a empresa e a pessoa da própria sessão. novidades_lidas é da empresa (RLS).
-- Nascem vazias: sem publicação do dono, o ERP não muda.
-- +goose Up

CREATE TABLE plataforma_novidades (
  id            uuid PRIMARY KEY,
  titulo        text NOT NULL CHECK (length(titulo) BETWEEN 3 AND 120),
  texto         text NOT NULL CHECK (length(texto) BETWEEN 3 AND 5000), -- texto puro; as quebras de linha são preservadas na tela
  alvo          text NOT NULL CHECK (alvo IN ('todas', 'algumas')),
  empresas      uuid[] NOT NULL DEFAULT '{}', -- sem FK de propósito: a lista é do dono
  estado        text NOT NULL DEFAULT 'rascunho' CHECK (estado IN ('rascunho', 'publicada', 'retirada')),
  publicada_em  timestamptz,
  retirada_em   timestamptz,
  criado_por    text NOT NULL,
  criado_em     timestamptz NOT NULL DEFAULT now(),
  atualizado_em timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX plataforma_novidades_publicadas ON plataforma_novidades (publicada_em DESC) WHERE estado = 'publicada';

CREATE TABLE plataforma_pesquisas (
  id           uuid PRIMARY KEY,
  pergunta     text NOT NULL CHECK (length(pergunta) BETWEEN 3 AND 200),
  alvo         text NOT NULL CHECK (alvo IN ('todas', 'algumas')),
  empresas     uuid[] NOT NULL DEFAULT '{}',
  criado_por   text NOT NULL,
  criado_em    timestamptz NOT NULL DEFAULT now(),
  encerrada_em timestamptz
);
-- no máximo uma pesquisa ativa
CREATE UNIQUE INDEX plataforma_pesquisas_ativa ON plataforma_pesquisas ((true)) WHERE encerrada_em IS NULL;

-- Uma linha por pessoa e pesquisa: pedida_em quando o cartão apareceu, respondida_em ou dispensada_em quando a pessoa decidiu.
-- A coluna se chama empresa_id (e não tenant_id) porque a tabela é da plataforma.
CREATE TABLE plataforma_pesquisas_respostas (
  pesquisa_id   uuid NOT NULL REFERENCES plataforma_pesquisas(id) ON DELETE CASCADE,
  user_id       uuid NOT NULL,
  empresa_id    uuid NOT NULL,
  pedida_em     timestamptz NOT NULL DEFAULT now(),
  respondida_em timestamptz,
  dispensada_em timestamptz,
  nota          smallint CHECK (nota BETWEEN 0 AND 10),
  comentario    text NOT NULL DEFAULT '' CHECK (length(comentario) <= 1000), -- texto de terceiro: nunca vai à IA, ao GitHub nem ao orquestrador
  PRIMARY KEY (pesquisa_id, user_id),
  CHECK (respondida_em IS NULL OR nota IS NOT NULL)
);
CREATE INDEX plataforma_pesquisas_respostas_pessoa ON plataforma_pesquisas_respostas (user_id, pedida_em DESC);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['plataforma_novidades', 'plataforma_pesquisas', 'plataforma_pesquisas_respostas'] LOOP
    EXECUTE format('REVOKE ALL ON %I FROM PUBLIC', t);
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
      EXECUTE format('REVOKE ALL ON %I FROM nitrous_app', t);
    END IF;
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY sys_console ON %I FOR ALL TO nitrous_sys USING (true) WITH CHECK (true)', t);
    EXECUTE format('GRANT SELECT, INSERT, UPDATE ON %I TO nitrous_sys', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- Marca de «lida» de cada pessoa. A FK para a novidade é simples (a tabela da plataforma não tem tenant_id).
CREATE TABLE novidades_lidas (
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  novidade_id uuid NOT NULL REFERENCES plataforma_novidades(id) ON DELETE CASCADE,
  user_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  lida_em     timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, user_id, novidade_id)
);
ALTER TABLE novidades_lidas ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON novidades_lidas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
REVOKE ALL ON novidades_lidas FROM nitrous_app;
GRANT SELECT, INSERT ON novidades_lidas TO nitrous_app;

SELECT app_fk_tenant();

-- Novidades publicadas para a empresa da sessão (no máximo 20, da mais nova para a mais antiga).
-- +goose StatementBegin
CREATE FUNCTION app_novidades_plataforma() RETURNS TABLE (id uuid, titulo text, texto text, publicada_em timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT n.id, n.titulo, n.texto, n.publicada_em FROM plataforma_novidades n
  WHERE app_tenant() IS NOT NULL AND n.estado = 'publicada' AND (n.alvo = 'todas' OR app_tenant() = ANY (n.empresas))
  ORDER BY n.publicada_em DESC LIMIT 20
$$;
-- +goose StatementEnd

-- A pesquisa a mostrar para a pessoa da sessão: a ativa, se alcança a empresa, se a pessoa ainda não respondeu nem dispensou e se
-- nenhuma OUTRA pesquisa foi pedida a ela nos últimos 90 dias.
-- +goose StatementBegin
CREATE FUNCTION app_pesquisa_plataforma() RETURNS TABLE (id uuid, pergunta text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  WITH eu AS (SELECT NULLIF(current_setting('app.user_id', true), '')::uuid AS u)
  SELECT p.id, p.pergunta FROM plataforma_pesquisas p, eu
  WHERE app_tenant() IS NOT NULL AND eu.u IS NOT NULL AND p.encerrada_em IS NULL
    AND (p.alvo = 'todas' OR app_tenant() = ANY (p.empresas))
    AND NOT EXISTS (SELECT 1 FROM plataforma_pesquisas_respostas r WHERE r.user_id = eu.u
      AND ((r.pesquisa_id = p.id AND (r.respondida_em IS NOT NULL OR r.dispensada_em IS NOT NULL))
        OR (r.pesquisa_id <> p.id AND r.pedida_em > now() - interval '90 days')))
$$;
-- +goose StatementEnd

-- Registra o que a pessoa fez com a pesquisa («exibida», «responder» ou «dispensar»). Falso = a pesquisa não está disponível a ela.
-- +goose StatementBegin
CREATE FUNCTION app_pesquisa_registrar(p_id uuid, p_acao text, p_nota integer, p_comentario text) RETURNS boolean
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
  v_user uuid := NULLIF(current_setting('app.user_id', true), '')::uuid;
  v_linhas integer;
BEGIN
  IF p_acao NOT IN ('exibida', 'responder', 'dispensar') OR (p_acao = 'responder' AND p_nota IS NULL) THEN
    RETURN false;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM app_pesquisa_plataforma() a WHERE a.id = p_id) THEN
    RETURN false;
  END IF;
  INSERT INTO plataforma_pesquisas_respostas AS r (pesquisa_id, user_id, empresa_id, respondida_em, dispensada_em, nota, comentario)
  VALUES (p_id, v_user, app_tenant(),
    CASE WHEN p_acao = 'responder' THEN now() END, CASE WHEN p_acao = 'dispensar' THEN now() END,
    CASE WHEN p_acao = 'responder' THEN p_nota END, CASE WHEN p_acao = 'responder' THEN coalesce(p_comentario, '') ELSE '' END)
  ON CONFLICT (pesquisa_id, user_id) DO UPDATE SET respondida_em = EXCLUDED.respondida_em, dispensada_em = EXCLUDED.dispensada_em,
    nota = EXCLUDED.nota, comentario = EXCLUDED.comentario
    WHERE p_acao <> 'exibida' AND r.respondida_em IS NULL AND r.dispensada_em IS NULL;
  GET DIAGNOSTICS v_linhas = ROW_COUNT;
  -- «exibida» repetida não muda nada e não é erro; resposta ou dispensa concorrente já decidida devolve falso
  RETURN v_linhas > 0 OR p_acao = 'exibida';
END $$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION app_novidades_plataforma(), app_pesquisa_plataforma(), app_pesquisa_registrar(uuid, text, integer, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_novidades_plataforma(), app_pesquisa_plataforma(), app_pesquisa_registrar(uuid, text, integer, text) TO nitrous_app;

-- +goose Down
DROP FUNCTION app_pesquisa_registrar(uuid, text, integer, text);
DROP FUNCTION app_pesquisa_plataforma();
DROP FUNCTION app_novidades_plataforma();
DROP TABLE novidades_lidas;
DROP TABLE plataforma_pesquisas_respostas;
DROP TABLE plataforma_pesquisas;
DROP TABLE plataforma_novidades;
