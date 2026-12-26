-- +goose Up
-- Correções da revisão do Modo vendedor (VC-01/VC-08), sobre a 0092 e a 0091.
--
-- C1. app_xact_mais_antiga() é SECURITY DEFINER. Com `search_path = pg_catalog` (sem pg_temp) o Postgres procura os objetos
--     temporários PRIMEIRO: o nitrous_app criava um `pg_temp.pg_stat_activity` e a função rodava como o dono (superusuário).
--     Agora: pg_temp por último, tudo qualificado e dono = papel sem login que só tem pg_read_all_stats.
--     A criação do papel é «o que der»: se quem migra não pode criar papel (banco gerenciado), a função fica com o dono de hoje,
--     já blindada, e o servidor confere na subida se ela enxerga as outras sessões (platform/sincronia).
-- M2. O saldo e o preço deixam de atualizar `itens` (UPDATE não-HOT numa linha com 8 índices e trava de linha entre lojas).
--     Quem diz que o item mudou passa a ser a própria linha filha (item_lojas.updated_at e item_precos.updated_at, que já
--     existem desde a 0088, e passam a mudar só quando o saldo ou o preço mudam); o delta junta os dois. Os triggers de INSERT/UPDATE do saldo e do preço saem; os de DELETE ficam
--     (só rodam dentro da edição do item, que já atualiza `itens` na mesma transação).
-- M3. pessoas_updated_at só dispara quando algo muda de fato.
-- L.  campo_perfis_percentuais ganha FORCE ROW LEVEL SECURITY, como o resto.

-- +goose StatementBegin
DO $$
BEGIN
  -- Duas migrações no mesmo instante (ambiente novo) podem tentar criar o papel ao mesmo tempo: quem perde cai em duplicate_object
  -- (ou unique_violation, na corrida do catálogo) e segue, porque o papel já existe.
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_stats') THEN
    BEGIN
      CREATE ROLE nitrous_stats NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION;
    EXCEPTION
      WHEN duplicate_object OR unique_violation THEN
        NULL;
      WHEN insufficient_privilege THEN
        RAISE WARNING 'sem permissão para criar o papel nitrous_stats: app_xact_mais_antiga() segue com o dono atual';
    END;
  END IF;
  -- só tenta o GRANT se o papel existe; se ele existe e o GRANT falha, é outro problema e o aviso diz isso
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_stats') THEN
    BEGIN
      GRANT pg_read_all_stats TO nitrous_stats;
    EXCEPTION WHEN insufficient_privilege THEN
      RAISE WARNING 'o papel nitrous_stats existe, mas não foi possível dar a ele pg_read_all_stats (sem essa permissão, o cursor do campo usa a folga grande)';
    END;
  END IF;
END $$;

CREATE OR REPLACE FUNCTION app_xact_mais_antiga() RETURNS timestamptz LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
  SELECT pg_catalog.min(a.xact_start) FROM pg_catalog.pg_stat_activity a
   WHERE a.datname = pg_catalog.current_database() AND a.backend_type = 'client backend' AND a.xact_start IS NOT NULL AND a.pid <> pg_catalog.pg_backend_pid()
$f$;

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_stats') THEN
    -- trocar o dono pede CREATE no schema do objeto; dá e tira
    GRANT USAGE, CREATE ON SCHEMA public TO nitrous_stats;
    ALTER FUNCTION app_xact_mais_antiga() OWNER TO nitrous_stats;
    REVOKE CREATE ON SCHEMA public FROM nitrous_stats;
  END IF;
EXCEPTION WHEN insufficient_privilege THEN
  RAISE WARNING 'sem permissão para trocar o dono de app_xact_mais_antiga()';
END $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_xact_mais_antiga() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_xact_mais_antiga() TO nitrous_app;

-- M2: o saldo e o preço não tocam mais o item
DROP TRIGGER item_lojas_catalogo_ins ON item_lojas;
DROP TRIGGER item_lojas_catalogo_upd ON item_lojas;
DROP TRIGGER item_precos_catalogo_ins ON item_precos;
DROP TRIGGER item_precos_catalogo_upd ON item_precos;
CREATE INDEX item_lojas_catalogo_idx ON item_lojas (tenant_id, loja_id, updated_at);
CREATE INDEX item_precos_catalogo_idx ON item_precos (tenant_id, updated_at);
-- o `updated_at` dessas linhas passa a ser o que o delta lê: só muda quando o saldo ou o preço mudam de fato (mínimo, máximo e afins não reenviam o item)
DROP TRIGGER item_lojas_updated_at ON item_lojas;
DROP TRIGGER item_precos_updated_at ON item_precos;
CREATE TRIGGER item_lojas_updated_ins BEFORE INSERT ON item_lojas FOR EACH ROW EXECUTE FUNCTION app_toca_updated_at();
CREATE TRIGGER item_lojas_updated_upd BEFORE UPDATE ON item_lojas FOR EACH ROW WHEN (OLD.atual IS DISTINCT FROM NEW.atual) EXECUTE FUNCTION app_toca_updated_at();
CREATE TRIGGER item_precos_updated_ins BEFORE INSERT ON item_precos FOR EACH ROW EXECUTE FUNCTION app_toca_updated_at();
CREATE TRIGGER item_precos_updated_upd BEFORE UPDATE ON item_precos FOR EACH ROW WHEN (OLD.valor IS DISTINCT FROM NEW.valor) EXECUTE FUNCTION app_toca_updated_at();

-- M3
DROP TRIGGER pessoas_updated_at ON pessoas;
CREATE TRIGGER pessoas_updated_at BEFORE UPDATE ON pessoas FOR EACH ROW WHEN (OLD.* IS DISTINCT FROM NEW.*) EXECUTE FUNCTION app_toca_updated_at();

ALTER TABLE campo_perfis_percentuais FORCE ROW LEVEL SECURITY;

-- A1/A4 (assinatura presencial): assinar de novo depois de «documento alterado». A assinatura antiga fica no histórico
-- (substituida_em) e a regra «uma assinatura válida por documento» passa a olhar só as que não foram substituídas.
ALTER TABLE assinaturas ADD COLUMN substituida_em timestamptz;
DROP INDEX assinaturas_pedido_uq;
CREATE UNIQUE INDEX assinaturas_pedido_uq ON assinaturas (tenant_id, pedido_id) WHERE substituida_em IS NULL;

-- +goose Down
-- Volta a função como estava na 0092: corpo sem pg_temp e dono de quem reverte (a 0092 a criou com ele). Quem reverte precisa poder
-- trocar o dono da função (superusuário, como na dev e na CI, ou o mesmo papel de quem sobe a 0093). O papel nitrous_stats FICA:
-- pode ter sido criado por outro ambiente ou usado em outro lugar, e o DROP ROLE pede privilégio que quem reverte pode não ter.
-- Se quiser removê-lo, faça à mão, depois de conferir que nada mais depende dele.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_xact_mais_antiga() RETURNS timestamptz LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog AS $$
  SELECT min(xact_start) FROM pg_stat_activity
   WHERE datname = current_database() AND backend_type = 'client backend' AND xact_start IS NOT NULL AND pid <> pg_backend_pid()
$$;
-- +goose StatementEnd
ALTER FUNCTION app_xact_mais_antiga() OWNER TO CURRENT_USER;
REVOKE ALL ON FUNCTION app_xact_mais_antiga() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_xact_mais_antiga() TO nitrous_app;
DROP INDEX assinaturas_pedido_uq;
DELETE FROM assinaturas a USING assinaturas b WHERE a.pedido_id = b.pedido_id AND a.substituida_em IS NOT NULL AND b.substituida_em IS NULL;
CREATE UNIQUE INDEX assinaturas_pedido_uq ON assinaturas (tenant_id, pedido_id);
ALTER TABLE assinaturas DROP COLUMN substituida_em;
ALTER TABLE campo_perfis_percentuais NO FORCE ROW LEVEL SECURITY;
DROP TRIGGER pessoas_updated_at ON pessoas;
CREATE TRIGGER pessoas_updated_at BEFORE UPDATE ON pessoas FOR EACH ROW EXECUTE FUNCTION app_toca_updated_at();
DROP TRIGGER item_precos_updated_upd ON item_precos;
DROP TRIGGER item_precos_updated_ins ON item_precos;
DROP TRIGGER item_lojas_updated_upd ON item_lojas;
DROP TRIGGER item_lojas_updated_ins ON item_lojas;
CREATE TRIGGER item_lojas_updated_at BEFORE INSERT OR UPDATE ON item_lojas FOR EACH ROW EXECUTE FUNCTION app_toca_updated_at();
CREATE TRIGGER item_precos_updated_at BEFORE INSERT OR UPDATE ON item_precos FOR EACH ROW EXECUTE FUNCTION app_toca_updated_at();
DROP INDEX item_precos_catalogo_idx;
DROP INDEX item_lojas_catalogo_idx;
CREATE TRIGGER item_precos_catalogo_ins AFTER INSERT ON item_precos FOR EACH ROW EXECUTE FUNCTION app_catalogo_filho();
CREATE TRIGGER item_precos_catalogo_upd AFTER UPDATE ON item_precos FOR EACH ROW WHEN (OLD.valor IS DISTINCT FROM NEW.valor) EXECUTE FUNCTION app_catalogo_filho();
CREATE TRIGGER item_lojas_catalogo_ins AFTER INSERT ON item_lojas FOR EACH ROW EXECUTE FUNCTION app_catalogo_filho();
CREATE TRIGGER item_lojas_catalogo_upd AFTER UPDATE ON item_lojas FOR EACH ROW WHEN (OLD.atual IS DISTINCT FROM NEW.atual) EXECUTE FUNCTION app_catalogo_filho();
