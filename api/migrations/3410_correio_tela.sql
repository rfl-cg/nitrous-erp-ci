-- CD-35 (73B): a tela do e-mail da empresa no console. Assinatura por endereço, modelos de mensagem, o motivo de um envio que não
-- saiu e a abertura de chamado a partir de um e-mail (o chamado é da empresa: só por função com colunas fixas, como em 0370).
-- +goose Up
SET LOCAL lock_timeout = '10s';

ALTER TABLE plataforma_correio_enderecos ADD COLUMN assinatura text NOT NULL DEFAULT '' CHECK (length(assinatura) <= 2000);
ALTER TABLE plataforma_correio_mensagens ADD COLUMN erro_envio text NOT NULL DEFAULT '' CHECK (erro_envio IN ('', 'bloqueio_provedor', 'nao_enviado', 'incerto'));
CREATE INDEX plataforma_correio_mensagens_agendadas ON plataforma_correio_mensagens (agendada_para) WHERE estado_envio IN ('agendada', 'enviando');

CREATE TABLE plataforma_correio_modelos (
  id            uuid PRIMARY KEY,
  nome          text NOT NULL UNIQUE CHECK (length(nome) BETWEEN 1 AND 80),
  assunto       text NOT NULL DEFAULT '' CHECK (length(assunto) <= 200),
  texto         text NOT NULL CHECK (length(texto) BETWEEN 1 AND 20000),
  atualizado_em timestamptz NOT NULL DEFAULT now()
);

-- +goose StatementBegin
DO $$
BEGIN
  ALTER TABLE plataforma_correio_modelos ENABLE ROW LEVEL SECURITY;
  ALTER TABLE plataforma_correio_modelos FORCE ROW LEVEL SECURITY;
  CREATE POLICY sys_console ON plataforma_correio_modelos FOR ALL TO nitrous_sys USING (true) WITH CHECK (true);
  REVOKE ALL ON plataforma_correio_modelos FROM PUBLIC;
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    REVOKE ALL ON plataforma_correio_modelos FROM nitrous_app;
  END IF;
  GRANT SELECT, INSERT, UPDATE, DELETE ON plataforma_correio_modelos TO nitrous_sys;
END $$;
-- +goose StatementEnd

-- Quem é o remetente: só o usuário ATIVO com exatamente aquele e-mail (único no sistema). Não devolve mais nada da empresa.
-- +goose StatementBegin
CREATE FUNCTION app_console_correio_remetente(p_email text) RETURNS TABLE (user_id uuid, empresa_id uuid, empresa text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT u.id, t.id, t.nome FROM users u JOIN tenants t ON t.id = u.tenant_id WHERE lower(u.email) = lower(p_email) AND u.ativo
$$;
-- +goose StatementEnd

-- Abre o chamado em nome do remetente, na empresa escolhida, e devolve id e número. Repetir o mesmo origem_id devolve o mesmo chamado;
-- quem não é usuário ativo daquela empresa não devolve linha.
-- +goose StatementBegin
CREATE FUNCTION app_console_suporte_abrir(p_id uuid, p_msg uuid, p_empresa uuid, p_email text, p_origem text, p_assunto text, p_texto text)
RETURNS TABLE (id uuid, numero bigint)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE u users%ROWTYPE;
BEGIN
  SELECT * INTO u FROM users x WHERE x.tenant_id = p_empresa AND lower(x.email) = lower(p_email) AND x.ativo;
  IF NOT FOUND THEN RETURN; END IF;
  PERFORM pg_advisory_xact_lock(hashtext('suporte-origem:' || p_empresa::text || p_origem));
  RETURN QUERY SELECT c.id, c.numero FROM suporte_chamados c WHERE c.tenant_id = p_empresa AND c.origem_id = p_origem;
  IF FOUND THEN RETURN; END IF;
  INSERT INTO suporte_chamados (id, tenant_id, user_id, autor_nome, autor_email, origem_id, assunto)
    VALUES (p_id, p_empresa, u.id, u.nome, u.email, p_origem, p_assunto);
  INSERT INTO suporte_mensagens (id, tenant_id, chamado_id, autor, autor_nome, texto) VALUES (p_msg, p_empresa, p_id, 'empresa', u.nome, p_texto);
  RETURN QUERY SELECT c.id, c.numero FROM suporte_chamados c WHERE c.id = p_id;
END $$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION app_console_correio_remetente(text), app_console_suporte_abrir(uuid, uuid, uuid, text, text, text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_console_correio_remetente(text), app_console_suporte_abrir(uuid, uuid, uuid, text, text, text, text) TO nitrous_sys;
SELECT app_fk_tenant();

-- +goose Down
DROP FUNCTION app_console_suporte_abrir(uuid, uuid, uuid, text, text, text, text), app_console_correio_remetente(text);
DROP TABLE plataforma_correio_modelos;
DROP INDEX plataforma_correio_mensagens_agendadas;
ALTER TABLE plataforma_correio_mensagens DROP COLUMN erro_envio;
ALTER TABLE plataforma_correio_enderecos DROP COLUMN assinatura;
