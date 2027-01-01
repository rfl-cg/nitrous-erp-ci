-- AGE-01: assinatura da Agenda no calendário do aparelho (iCal). Cada pessoa tem no máximo UM link secreto ativo; o token só aparece
-- na criação e o banco guarda o SHA-256 dele. «Gerar novo link» revoga o anterior; revogar corta o acesso na hora (linha com revogado_em).
-- A rota pública (sem sessão) resolve o token por app_agenda_ical (SECURITY DEFINER, devolve só empresa e pessoa), como os links
-- públicos de documento (app_link_documento): o nitrous_sys não lê a tabela.
-- +goose Up
CREATE TABLE agenda_ical_tokens (
  id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id          uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  user_id            uuid NOT NULL REFERENCES users(id),
  token_hash         text NOT NULL CHECK (token_hash ~ '^[0-9a-f]{64}$'),
  criado_em          timestamptz NOT NULL DEFAULT now(),
  revogado_em        timestamptz,
  ultimo_acesso_em   timestamptz
);
CREATE UNIQUE INDEX agenda_ical_tokens_hash_idx ON agenda_ical_tokens (token_hash);
CREATE UNIQUE INDEX agenda_ical_tokens_ativo_idx ON agenda_ical_tokens (user_id) WHERE revogado_em IS NULL;
ALTER TABLE agenda_ical_tokens ENABLE ROW LEVEL SECURITY;
ALTER TABLE agenda_ical_tokens FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON agenda_ical_tokens USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- +goose StatementBegin
CREATE FUNCTION app_agenda_ical(p_hash text) RETURNS TABLE (tenant_id uuid, user_id uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
  v_tenant uuid;
  v_user uuid;
BEGIN
  IF p_hash IS NULL OR p_hash = '' THEN RETURN; END IF;
  SELECT k.tenant_id, k.user_id INTO v_tenant, v_user FROM public.agenda_ical_tokens k WHERE k.token_hash = p_hash AND k.revogado_em IS NULL;
  IF v_tenant IS NULL THEN RETURN; END IF;
  -- «Último acesso» para a tela; no máximo uma gravação por minuto por link.
  UPDATE public.agenda_ical_tokens k SET ultimo_acesso_em = now()
    WHERE k.token_hash = p_hash AND (k.ultimo_acesso_em IS NULL OR k.ultimo_acesso_em < now() - interval '1 minute');
  RETURN QUERY SELECT v_tenant, v_user;
END $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_agenda_ical(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_agenda_ical(text) TO nitrous_sys;

SELECT app_fk_tenant();

-- +goose Down
DROP FUNCTION app_agenda_ical(text);
DROP TABLE agenda_ical_tokens;
