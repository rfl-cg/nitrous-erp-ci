-- EMP-02b: a empresa criada por dentro do grupo e o vínculo dela nascem na MESMA transação do cadastro. Sem isto, o teto era
-- conferido depois do commit da empresa e uma corrida deixava empresa e usuário-membro sem vínculo. A função roda como dona das
-- tabelas do grupo (que o nitrous_app não toca): trava a linha do grupo, confere o teto e grava o vínculo do membro na empresa da
-- transação (app_tenant()); se o teto estourar, o erro desfaz o cadastro inteiro.
-- O teto mora aqui (uma fonte só); o teste Go confere que é o mesmo número de maxEmpresasGrupo.
-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app_grupo_max_empresas() RETURNS integer LANGUAGE sql IMMUTABLE AS $$ SELECT 10 $$;
-- +goose StatementEnd
GRANT EXECUTE ON FUNCTION app_grupo_max_empresas() TO nitrous_app;

-- +goose StatementBegin
CREATE FUNCTION app_grupo_vincular_membro(p_grupo uuid, p_pessoa uuid, p_user uuid, p_nome text) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE n integer;
BEGIN
  IF app_tenant() IS NULL THEN
    RAISE EXCEPTION 'sem empresa na transação' USING ERRCODE = '42501';
  END IF;
  -- o usuário precisa ser desta empresa: a função não liga usuário alheio a um grupo
  IF NOT EXISTS (SELECT 1 FROM users WHERE id = p_user AND tenant_id = app_tenant()) THEN
    RAISE EXCEPTION 'usuário não é da empresa' USING ERRCODE = '42501';
  END IF;
  -- só quem tem conta de origem ATIVA neste grupo, com esta pessoa, ganha um membro; e o usuário é um membro técnico
  IF NOT EXISTS (SELECT 1 FROM users WHERE id = p_user AND email LIKE 'membro-%@membro.nitrous.invalid') THEN
    RAISE EXCEPTION 'usuário não é um membro técnico' USING ERRCODE = '42501';
  END IF;
  IF NOT EXISTS (SELECT 1 FROM grupo_vinculos WHERE grupo_id = p_grupo AND pessoa_id = p_pessoa AND NOT membro AND ativo) THEN
    RAISE EXCEPTION 'pessoa sem vínculo de origem ativo no grupo' USING ERRCODE = '42501';
  END IF;
  PERFORM 1 FROM grupos_economicos WHERE id = p_grupo FOR UPDATE;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'grupo inexistente' USING ERRCODE = '23503';
  END IF;
  SELECT count(DISTINCT empresa_id) INTO n FROM grupo_vinculos WHERE grupo_id = p_grupo AND ativo;
  IF n + 1 > app_grupo_max_empresas() THEN
    RAISE EXCEPTION 'teto de empresas do grupo' USING ERRCODE = 'NG001';
  END IF;
  INSERT INTO grupo_vinculos (id, grupo_id, pessoa_id, empresa_id, user_id, nome, membro)
  VALUES (gen_random_uuid(), p_grupo, p_pessoa, app_tenant(), p_user, p_nome, true);
END $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_grupo_vincular_membro(uuid, uuid, uuid, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_grupo_vincular_membro(uuid, uuid, uuid, text) TO nitrous_app;

-- +goose Down
DROP FUNCTION app_grupo_vincular_membro(uuid, uuid, uuid, text);
DROP FUNCTION app_grupo_max_empresas();
