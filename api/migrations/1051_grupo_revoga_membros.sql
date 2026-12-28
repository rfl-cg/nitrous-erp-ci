-- EMP-02 (revisão): as sessões dos usuários-membros da pessoa não sobrevivem à perda da conta de origem. Na troca de senha, na
-- redefinição, na troca de e-mail e na desativação da conta de origem, o service chama esta função NA MESMA TRANSAÇÃO (nitrous_app ou
-- nitrous_sys): ela revoga os refresh tokens dos membros da mesma pessoa e marca os usuários para o access token antigo cair na hora.
-- SECURITY DEFINER porque grupo_vinculos é só do nitrous_sys e os membros estão em outras empresas. O nitrous_app só age sobre
-- uma conta da empresa da requisição.
-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app_grupo_revogar_membros(p_user uuid) RETURNS integer
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE n integer;
BEGIN
  WITH alvo AS (
    SELECT m.user_id FROM grupo_vinculos o JOIN grupo_vinculos m ON m.pessoa_id = o.pessoa_id AND m.membro
    WHERE o.user_id = p_user AND NOT o.membro
      AND (session_user = 'nitrous_sys' OR o.empresa_id = app_tenant())
  ), marca AS (
    UPDATE users u SET email_troca_revogou_sessoes = true FROM alvo WHERE u.id = alvo.user_id RETURNING u.id
  )
  UPDATE refresh_tokens r SET revoked_at = statement_timestamp()
  FROM alvo WHERE r.user_id = alvo.user_id AND (r.revoked_at IS NULL OR r.revoked_at > statement_timestamp());
  GET DIAGNOSTICS n = ROW_COUNT;
  RETURN n;
END $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_grupo_revogar_membros(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_grupo_revogar_membros(uuid) TO nitrous_app, nitrous_sys;

-- O teto de empresas do grupo trava a linha do grupo antes de contar (duas criações ou aceites juntos não passam do teto): FOR UPDATE
-- pede o privilégio de UPDATE e uma policy de UPDATE para o nitrous_sys.
GRANT UPDATE (nome) ON grupos_economicos TO nitrous_sys;
CREATE POLICY sys_atualizar ON grupos_economicos FOR UPDATE TO nitrous_sys USING (true) WITH CHECK (true);

-- +goose Down
DROP POLICY sys_atualizar ON grupos_economicos;
REVOKE UPDATE (nome) ON grupos_economicos FROM nitrous_sys;
DROP FUNCTION app_grupo_revogar_membros(uuid);
