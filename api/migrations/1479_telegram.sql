-- CON-11: Telegram pela Bot API oficial (equipe e, com consentimento, clientes). docs/modulos/integracoes.md (seção «Telegram»).
-- telegram_vinculos: chat ↔ pessoa da equipe (user_id) ou chat ↔ cliente (pessoa_id, com consentimento explícito).
-- telegram_codigos: código de uso único e vida curta do link t.me/<bot>?start=<código>; só o hash fica guardado.
-- telegram_bots: identidade do webhook do bot PRÓPRIO da empresa (o token vai cifrado em msg_canais, no cofre).
-- telegram_preferencias: categorias do sino que a pessoa LIGOU para espelhar no Telegram (sem linha = desligada).
-- O nitrous_sys NÃO lê estas tabelas: o que cruza empresas (achar o chat, consumir o código, achar o bot pelo webhook) passa pelas
-- funções SECURITY DEFINER abaixo, que devolvem só o mínimo.

-- +goose Up
CREATE TABLE telegram_vinculos (
  id               uuid PRIMARY KEY,
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  tipo             text NOT NULL CHECK (tipo IN ('equipe', 'cliente')),
  user_id          uuid REFERENCES users(id) ON DELETE CASCADE,
  pessoa_id        uuid REFERENCES pessoas(id) ON DELETE CASCADE,
  bot              text NOT NULL CHECK (bot IN ('plataforma', 'proprio')),
  chat_id          bigint NOT NULL,
  username         text NOT NULL DEFAULT '',
  modo             text NOT NULL DEFAULT 'assistente' CHECK (modo IN ('assistente', 'vender')),
  espelhar         boolean NOT NULL DEFAULT false,         -- opt-in: o conteúdo do sino sai para os servidores do Telegram só se a pessoa ligar
  consentimento_em timestamptz,
  vinculado_em     timestamptz NOT NULL DEFAULT now(),
  ultimo_uso_em    timestamptz,
  CHECK ((tipo = 'equipe' AND user_id IS NOT NULL AND pessoa_id IS NULL) OR (tipo = 'cliente' AND pessoa_id IS NOT NULL AND user_id IS NULL))
);
CREATE UNIQUE INDEX telegram_vinculos_usuario_uq ON telegram_vinculos (tenant_id, user_id) WHERE tipo = 'equipe';
CREATE UNIQUE INDEX telegram_vinculos_chat_equipe_uq ON telegram_vinculos (tenant_id, bot, chat_id) WHERE tipo = 'equipe';
-- no bot da plataforma o chat da equipe é de UMA empresa só (quem fala com o bot precisa saber de qual empresa é)
CREATE UNIQUE INDEX telegram_vinculos_chat_plataforma_uq ON telegram_vinculos (chat_id) WHERE tipo = 'equipe' AND bot = 'plataforma';
CREATE UNIQUE INDEX telegram_vinculos_cliente_uq ON telegram_vinculos (tenant_id, pessoa_id, bot, chat_id) WHERE tipo = 'cliente';
CREATE INDEX telegram_vinculos_chat_idx ON telegram_vinculos (chat_id, bot);
-- FKs compostas (tenant_id, coluna) precisam de índice que comece por elas (TestArquiteturaFKCompostaTemIndice)
CREATE INDEX telegram_vinculos_user_idx ON telegram_vinculos (tenant_id, user_id) WHERE user_id IS NOT NULL;
CREATE INDEX telegram_vinculos_pessoa_idx ON telegram_vinculos (tenant_id, pessoa_id) WHERE pessoa_id IS NOT NULL;

CREATE TABLE telegram_codigos (
  id              uuid PRIMARY KEY,
  tenant_id       uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  hash            bytea NOT NULL UNIQUE,
  tipo            text NOT NULL CHECK (tipo IN ('equipe', 'cliente')),
  user_id         uuid REFERENCES users(id) ON DELETE CASCADE,
  pessoa_id       uuid REFERENCES pessoas(id) ON DELETE CASCADE,
  bot             text NOT NULL CHECK (bot IN ('plataforma', 'proprio')),
  criado_por_nome text NOT NULL DEFAULT '',
  criado_em       timestamptz NOT NULL DEFAULT now(),
  expira_em       timestamptz NOT NULL,
  usado_em        timestamptz,
  CHECK ((tipo = 'equipe' AND user_id IS NOT NULL AND pessoa_id IS NULL) OR (tipo = 'cliente' AND pessoa_id IS NOT NULL AND user_id IS NULL))
);
CREATE INDEX telegram_codigos_expira_idx ON telegram_codigos (expira_em);
CREATE INDEX telegram_codigos_user_idx ON telegram_codigos (tenant_id, user_id) WHERE user_id IS NOT NULL;
CREATE INDEX telegram_codigos_pessoa_idx ON telegram_codigos (tenant_id, pessoa_id) WHERE pessoa_id IS NOT NULL;

CREATE TABLE telegram_bots (
  tenant_id     uuid PRIMARY KEY REFERENCES tenants(id),
  webhook_id    text NOT NULL UNIQUE,
  secret_hash   bytea NOT NULL,
  bot_id        bigint,
  username      text NOT NULL DEFAULT '',
  verificado_em timestamptz,
  erro          text NOT NULL DEFAULT '',
  atualizado_em timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE telegram_preferencias (
  tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  user_id   uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  categoria text NOT NULL CHECK (categoria IN ('fiscal', 'estoque', 'financeiro', 'compras', 'vendas', 'sistema', 'agenda')),
  ativo     boolean NOT NULL,
  PRIMARY KEY (user_id, categoria)
);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['telegram_vinculos', 'telegram_codigos', 'telegram_bots', 'telegram_preferencias'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
    EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO nitrous_app', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- Código do link: só vale se ainda não foi usado e não venceu.
-- +goose StatementBegin
CREATE FUNCTION app_telegram_codigo(p_hash bytea) RETURNS TABLE (id uuid, tenant_id uuid, tipo text, user_id uuid, pessoa_id uuid, bot text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT c.id, c.tenant_id, c.tipo, c.user_id, c.pessoa_id, c.bot FROM telegram_codigos c
  WHERE c.hash = p_hash AND c.usado_em IS NULL AND c.expira_em > now()
$$;
-- +goose StatementEnd

-- O mesmo, pelo id (o botão «Aceito» do cliente leva o id do código, que ainda não foi consumido).
-- +goose StatementBegin
CREATE FUNCTION app_telegram_codigo_id(p_id uuid) RETURNS TABLE (id uuid, tenant_id uuid, tipo text, user_id uuid, pessoa_id uuid, bot text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT c.id, c.tenant_id, c.tipo, c.user_id, c.pessoa_id, c.bot FROM telegram_codigos c
  WHERE c.id = p_id AND c.usado_em IS NULL AND c.expira_em > now()
$$;
-- +goose StatementEnd

-- Consome o código (uma vez só) e grava o vínculo, na mesma transação. Erros: codigo_invalido, chat_ocupado.
-- +goose StatementBegin
CREATE FUNCTION app_telegram_vincular(p_codigo uuid, p_chat bigint, p_username text)
RETURNS TABLE (tenant_id uuid, vinculo_id uuid, tipo text, user_id uuid, pessoa_id uuid, bot text)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE c telegram_codigos%ROWTYPE; v uuid := gen_random_uuid();
BEGIN
  UPDATE telegram_codigos SET usado_em = now() WHERE id = p_codigo AND usado_em IS NULL AND expira_em > now() RETURNING * INTO c;
  IF NOT FOUND THEN RAISE EXCEPTION 'codigo_invalido'; END IF;
  IF c.tipo = 'equipe' THEN
    IF c.bot = 'plataforma' AND EXISTS (SELECT 1 FROM telegram_vinculos x WHERE x.chat_id = p_chat AND x.tipo = 'equipe' AND x.bot = 'plataforma' AND x.user_id <> c.user_id) THEN
      RAISE EXCEPTION 'chat_ocupado' USING ERRCODE = 'NT001';
    END IF;
    IF EXISTS (SELECT 1 FROM telegram_vinculos x WHERE x.tenant_id = c.tenant_id AND x.chat_id = p_chat AND x.tipo = 'equipe' AND x.bot = c.bot AND x.user_id <> c.user_id) THEN
      RAISE EXCEPTION 'chat_ocupado' USING ERRCODE = 'NT001';
    END IF;
    DELETE FROM telegram_vinculos WHERE telegram_vinculos.tenant_id = c.tenant_id AND telegram_vinculos.user_id = c.user_id AND telegram_vinculos.tipo = 'equipe';
    INSERT INTO telegram_vinculos (id, tenant_id, tipo, user_id, bot, chat_id, username) VALUES (v, c.tenant_id, 'equipe', c.user_id, c.bot, p_chat, left(coalesce(p_username, ''), 64));
  ELSE
    DELETE FROM telegram_vinculos WHERE telegram_vinculos.tenant_id = c.tenant_id AND telegram_vinculos.pessoa_id = c.pessoa_id AND telegram_vinculos.chat_id = p_chat AND telegram_vinculos.tipo = 'cliente' AND telegram_vinculos.bot = c.bot;
    INSERT INTO telegram_vinculos (id, tenant_id, tipo, pessoa_id, bot, chat_id, username, consentimento_em) VALUES (v, c.tenant_id, 'cliente', c.pessoa_id, c.bot, p_chat, left(coalesce(p_username, ''), 64), now());
  END IF;
  RETURN QUERY SELECT c.tenant_id, v, c.tipo, c.user_id, c.pessoa_id, c.bot;
END $$;
-- +goose StatementEnd

-- Quem é este chat: os vínculos dele neste bot (p_tenant nulo = todas as empresas; o bot próprio já informa a empresa).
-- +goose StatementBegin
CREATE FUNCTION app_telegram_vinculos(p_chat bigint, p_bot text, p_tenant uuid) RETURNS TABLE (tenant_id uuid, id uuid, tipo text, user_id uuid, pessoa_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT v.tenant_id, v.id, v.tipo, v.user_id, v.pessoa_id FROM telegram_vinculos v
  WHERE v.chat_id = p_chat AND v.bot = p_bot AND (p_tenant IS NULL OR v.tenant_id = p_tenant) ORDER BY v.tipo, v.vinculado_em LIMIT 50
$$;
-- +goose StatementEnd

-- /sair: apaga os vínculos do chat e devolve o que foi apagado (para revogar o consentimento dos clientes, dentro de cada empresa).
-- +goose StatementBegin
CREATE FUNCTION app_telegram_sair(p_chat bigint, p_bot text, p_tenant uuid) RETURNS TABLE (tenant_id uuid, tipo text, pessoa_id uuid)
LANGUAGE sql SECURITY DEFINER SET search_path = public, pg_temp AS $$
  DELETE FROM telegram_vinculos v WHERE v.chat_id = p_chat AND v.bot = p_bot AND (p_tenant IS NULL OR v.tenant_id = p_tenant) RETURNING v.tenant_id, v.tipo, v.pessoa_id
$$;
-- +goose StatementEnd

-- Bot próprio: de que empresa é o webhook e qual o hash do segredo esperado no cabeçalho.
-- +goose StatementBegin
CREATE FUNCTION app_telegram_bot(p_webhook text) RETURNS TABLE (tenant_id uuid, secret_hash bytea)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT b.tenant_id, b.secret_hash FROM telegram_bots b WHERE b.webhook_id = p_webhook
$$;
-- +goose StatementEnd

-- Central (console do dono): só contagens, sem chat nem nome.
-- +goose StatementBegin
CREATE FUNCTION app_console_telegram() RETURNS TABLE (tenant_id uuid, tipo text, bot text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT tenant_id, tipo, bot FROM telegram_vinculos
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION app_console_telegram_bots() RETURNS TABLE (tenant_id uuid, erro text, verificado_em timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT tenant_id, erro, verificado_em FROM telegram_bots
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION app_telegram_codigo(bytea), app_telegram_codigo_id(uuid), app_telegram_vincular(uuid, bigint, text), app_telegram_vinculos(bigint, text, uuid), app_telegram_sair(bigint, text, uuid),
  app_telegram_bot(text), app_console_telegram(), app_console_telegram_bots() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_telegram_codigo(bytea), app_telegram_codigo_id(uuid), app_telegram_vincular(uuid, bigint, text), app_telegram_vinculos(bigint, text, uuid), app_telegram_sair(bigint, text, uuid),
  app_telegram_bot(text), app_console_telegram(), app_console_telegram_bots() TO nitrous_sys;

SELECT app_fk_tenant();

-- +goose Down
DROP FUNCTION app_console_telegram_bots(), app_console_telegram(), app_telegram_bot(text), app_telegram_sair(bigint, text, uuid), app_telegram_vinculos(bigint, text, uuid),
  app_telegram_vincular(uuid, bigint, text), app_telegram_codigo_id(uuid), app_telegram_codigo(bytea);
DROP TABLE telegram_preferencias, telegram_bots, telegram_codigos, telegram_vinculos;
