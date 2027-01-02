-- +goose NO TRANSACTION
-- motor-63: som parecido no motor de busca («ipe» acha «Ypê», «xampu» acha «Shampoo»). app_som é a mesma forma falada de
-- busca.Som (internal/platform/busca/som.go): mude as duas juntas (TestSomIgualNoBancoENoGo).
--
-- A forma falada de produtos/serviços e de clientes/fornecedores fica em tabelas próprias (itens_som, pessoas_som), mantidas por
-- gatilho. Uma coluna nova em itens/pessoas reescreveria a tabela ou, preenchida por UPDATE, mexeria em updated_at e versões de
-- todos os cadastros (e a sincronização e o «alguém alterou» enxergariam mudança onde não houve).
--
-- Produção: fora de transação, para nada segurar as escritas. A carga inicial só LÊ itens e pessoas; os gatilhos entram antes dela
-- (quem gravar durante a carga já é atendido) e pedem uma trava curta, com lock_timeout. Tudo é repetível: se parar no meio,
-- rode de novo.

-- plpgsql, e não sql: o gatilho chama as funções linha a linha e uma função sql com SET seria planejada de novo em cada linha.

-- +goose Up
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_som_w(t text, w text) RETURNS text LANGUAGE plpgsql IMMUTABLE PARALLEL SAFE STRICT
SET search_path = pg_catalog AS $$
BEGIN
  RETURN btrim(replace(replace(replace(
    regexp_replace(regexp_replace(
      translate(
        replace(replace(replace(replace(replace(replace(replace(replace(replace(replace(replace(
        replace(replace(replace(replace(replace(replace(
          translate(
            lower(translate(t,
              'ÁÀÂÃÄÉÈÊËÍÌÎÏÓÒÔÕÖÚÙÛÜÇÑáàâãäéèêëíìîïóòôõöúùûüçñ',
              'AAAAAEEEEIIIIOOOOOUUUUSNaaaaaeeeeiiiiooooouuuusn')),
            E'-_./\\,;:()[]{}+*&%$#@!?"\'|<>=^~`\t\r\n', repeat(' ', 64)),
        'ph', 'f'), 'sh', 'x'), 'th', 't'),
        'ch', chr(1)), 'lh', chr(2)), 'nh', chr(3)), 'h', ''),
        'y', 'i'), 'oo', 'u'),
        'ce', 'se'), 'ci', 'si'), 'que', 'ke'), 'qui', 'ki'), 'q', 'k'), 'ck', 'k'), 'c', 'k'),
        'w', w),
      'z', 's'),
    '([a-z])\1+', '\1', 'g'), ' +', ' ', 'g'),
  chr(1), 'ch'), chr(2), 'lh'), chr(3), 'nh'), ' ');
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_som(t text) RETURNS text LANGUAGE plpgsql IMMUTABLE PARALLEL SAFE STRICT
SET search_path = pg_catalog AS $$
BEGIN
  RETURN ' ' || public.app_som_w(t, 'v') || CASE WHEN t ~* 'w' THEN ' ' || public.app_som_w(t, 'u') ELSE '' END;
END $$;
-- +goose StatementEnd

-- A FK trava as gravações na tabela referida: sem prazo, uma gravação longa em aberto poria todas as outras na fila.
-- +goose StatementBegin
DO $$ BEGIN
  SET LOCAL lock_timeout = '10s';
  CREATE TABLE IF NOT EXISTS itens_som (
    tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id) ON DELETE CASCADE,
    item_id   uuid NOT NULL REFERENCES itens(id) ON DELETE CASCADE,
    som       text NOT NULL,
    PRIMARY KEY (tenant_id, item_id)
  );
END $$;
-- +goose StatementEnd
ALTER TABLE itens_som ENABLE ROW LEVEL SECURITY;
ALTER TABLE itens_som FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON itens_som;
CREATE POLICY tenant_isolation ON itens_som USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- +goose StatementBegin
DO $$ BEGIN
  SET LOCAL lock_timeout = '10s';
  CREATE TABLE IF NOT EXISTS pessoas_som (
    tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id) ON DELETE CASCADE,
    pessoa_id uuid NOT NULL REFERENCES pessoas(id) ON DELETE CASCADE,
    som       text NOT NULL,
    PRIMARY KEY (tenant_id, pessoa_id)
  );
END $$;
-- +goose StatementEnd
ALTER TABLE pessoas_som ENABLE ROW LEVEL SECURITY;
ALTER TABLE pessoas_som FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON pessoas_som;
CREATE POLICY tenant_isolation ON pessoas_som USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- As FKs compostas entram com as tabelas ainda vazias (a conferência não varre nada).
-- +goose StatementBegin
DO $$ BEGIN
  SET LOCAL lock_timeout = '10s';
  PERFORM app_fk_tenant();
END $$;
-- +goose StatementEnd

-- SECURITY DEFINER: quem grava o cadastro não precisa de acesso próprio à tabela derivada; a linha leva a empresa e o id do
-- próprio registro gravado.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_som_item() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  INSERT INTO itens_som (tenant_id, item_id, som)
  VALUES (NEW.tenant_id, NEW.id, app_som(concat_ws(' ', NEW.nome, NEW.busca)))
  ON CONFLICT (tenant_id, item_id) DO UPDATE SET som = EXCLUDED.som WHERE itens_som.som IS DISTINCT FROM EXCLUDED.som;
  RETURN NULL;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_som_pessoa() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  INSERT INTO pessoas_som (tenant_id, pessoa_id, som)
  VALUES (NEW.tenant_id, NEW.id, app_som(concat_ws(' ', NEW.nome, NEW.razao_social)))
  ON CONFLICT (tenant_id, pessoa_id) DO UPDATE SET som = EXCLUDED.som WHERE pessoas_som.som IS DISTINCT FROM EXCLUDED.som;
  RETURN NULL;
END $$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION app_som_item() FROM PUBLIC;
REVOKE ALL ON FUNCTION app_som_pessoa() FROM PUBLIC;

-- +goose StatementBegin
DO $$ BEGIN
  SET LOCAL lock_timeout = '10s';
  DROP TRIGGER IF EXISTS itens_som ON itens;
  CREATE TRIGGER itens_som AFTER INSERT OR UPDATE OF nome, busca ON itens FOR EACH ROW EXECUTE FUNCTION app_som_item();
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$ BEGIN
  SET LOCAL lock_timeout = '10s';
  DROP TRIGGER IF EXISTS pessoas_som ON pessoas;
  CREATE TRIGGER pessoas_som AFTER INSERT OR UPDATE OF nome, razao_social ON pessoas FOR EACH ROW EXECUTE FUNCTION app_som_pessoa();
END $$;
-- +goose StatementEnd

INSERT INTO itens_som (tenant_id, item_id, som)
SELECT tenant_id, id, app_som(concat_ws(' ', nome, busca)) FROM itens
ON CONFLICT DO NOTHING;

INSERT INTO pessoas_som (tenant_id, pessoa_id, som)
SELECT tenant_id, id, app_som(concat_ws(' ', nome, razao_social)) FROM pessoas
ON CONFLICT DO NOTHING;

SELECT app_fk_tenant();

-- +goose Down
DROP TRIGGER IF EXISTS itens_som ON itens;
DROP TRIGGER IF EXISTS pessoas_som ON pessoas;
DROP FUNCTION IF EXISTS app_som_item();
DROP FUNCTION IF EXISTS app_som_pessoa();
DROP TABLE IF EXISTS itens_som;
DROP TABLE IF EXISTS pessoas_som;
DROP FUNCTION IF EXISTS app_som(text);
DROP FUNCTION IF EXISTS app_som_w(text, text);
