-- +goose Up
-- VC-01 (correções da revisão): o delta do catálogo de campo passa a ler um instante por item, mantido por triggers, e a empresa
-- ganha uma versão do catálogo para o que o delta não enxerga.
--  * itens.catalogo_atualizado_em: sobe quando o item, uma variação, um preço, o saldo (de qualquer loja), o grupo (nome e marca
--    «aparece sem estoque») ou a unidade (sigla) mudam. Indexado; substitui o greatest() sobre subconsultas da 0088.
--  * campo_config.versao_catalogo: sobe quando muda o interruptor geral de estoque ou uma tabela de preço (nome, ativa, padrão,
--    criada, excluída, lojas). O cache que está numa versão antiga sincroniza tudo de novo (reiniciar).
--  * app_xact_mais_antiga(): início da transação aberta mais antiga do banco, para o cursor do delta não pular quem confirma depois.
--    SECURITY DEFINER para ler o pg_stat_activity inteiro (o nitrous_app só vê as próprias sessões); o dono precisa de pg_read_all_stats
--    (superusuário na dev e na CI). Devolve só um instante, nada mais da atividade.
ALTER TABLE itens ADD COLUMN catalogo_atualizado_em timestamptz NOT NULL DEFAULT now();
ALTER TABLE campo_config ADD COLUMN versao_catalogo bigint NOT NULL DEFAULT 1;
DROP INDEX itens_updated_idx;
CREATE INDEX itens_catalogo_idx ON itens (tenant_id, catalogo_atualizado_em, id) WHERE pai_id IS NULL;

-- +goose StatementBegin
CREATE FUNCTION app_xact_mais_antiga() RETURNS timestamptz LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog AS $$
  SELECT min(xact_start) FROM pg_stat_activity
   WHERE datname = current_database() AND backend_type = 'client backend' AND xact_start IS NOT NULL AND pid <> pg_backend_pid()
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_xact_mais_antiga() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_xact_mais_antiga() TO nitrous_app;

-- Marca o item e o pai dele (se for variação). Várias mudanças na mesma transação escrevem uma vez só.
-- +goose StatementBegin
CREATE FUNCTION app_catalogo_toca(p_item uuid) RETURNS void LANGUAGE sql AS $$
  UPDATE itens SET catalogo_atualizado_em = now()
   WHERE (id = p_item OR id = (SELECT pai_id FROM itens WHERE id = p_item)) AND catalogo_atualizado_em IS DISTINCT FROM now()
$$;

-- Item: toda mudança marca o item (e o pai, se for variação). O UPDATE que só mexe em catalogo_atualizado_em (vindo de filho, grupo ou
-- unidade) passa direto, sem mexer no updated_at.
CREATE FUNCTION app_itens_catalogo() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'UPDATE' THEN
    IF NEW.catalogo_atualizado_em IS DISTINCT FROM OLD.catalogo_atualizado_em THEN RETURN NEW; END IF;
    NEW.updated_at := now();
    NEW.catalogo_atualizado_em := now();
    IF NEW.pai_id IS NOT NULL THEN PERFORM app_catalogo_toca(NEW.pai_id); END IF;
    RETURN NEW;
  END IF;
  IF TG_OP = 'DELETE' THEN
    IF OLD.pai_id IS NOT NULL THEN PERFORM app_catalogo_toca(OLD.pai_id); END IF;
    RETURN OLD;
  END IF;
  IF NEW.pai_id IS NOT NULL THEN PERFORM app_catalogo_toca(NEW.pai_id); END IF;
  RETURN NEW;
END $$;

-- Preço e saldo: marcam o item dono da linha.
CREATE FUNCTION app_catalogo_filho() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'DELETE' THEN PERFORM app_catalogo_toca(OLD.item_id); RETURN OLD; END IF;
  PERFORM app_catalogo_toca(NEW.item_id);
  RETURN NEW;
END $$;

-- Grupo (nome, marca do campo) e unidade (sigla): marcam os produtos deles.
CREATE FUNCTION app_catalogo_grupo() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  UPDATE itens SET catalogo_atualizado_em = now() WHERE grupo_id = NEW.id AND pai_id IS NULL AND catalogo_atualizado_em IS DISTINCT FROM now();
  RETURN NEW;
END $$;
CREATE FUNCTION app_catalogo_unidade() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  UPDATE itens SET catalogo_atualizado_em = now() WHERE unidade_id = NEW.id AND pai_id IS NULL AND catalogo_atualizado_em IS DISTINCT FROM now();
  RETURN NEW;
END $$;

-- Versão do catálogo da empresa.
CREATE FUNCTION app_catalogo_versao() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE t uuid;
BEGIN
  IF TG_OP = 'DELETE' THEN t := OLD.tenant_id; ELSE t := NEW.tenant_id; END IF;
  INSERT INTO campo_config (tenant_id, versao_catalogo) VALUES (t, 2)
    ON CONFLICT (tenant_id) DO UPDATE SET versao_catalogo = campo_config.versao_catalogo + 1, updated_at = now();
  RETURN NULL;
END $$;
CREATE FUNCTION app_campo_config_versao() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  NEW.versao_catalogo := OLD.versao_catalogo + 1;
  RETURN NEW;
END $$;
-- +goose StatementEnd

-- o trigger antigo (sem filtro) dá lugar ao que também marca o catálogo
DROP TRIGGER itens_updated_at ON itens;
CREATE TRIGGER itens_catalogo_upd BEFORE UPDATE ON itens FOR EACH ROW WHEN (OLD.* IS DISTINCT FROM NEW.*) EXECUTE FUNCTION app_itens_catalogo();
CREATE TRIGGER itens_catalogo_ins AFTER INSERT ON itens FOR EACH ROW WHEN (NEW.pai_id IS NOT NULL) EXECUTE FUNCTION app_itens_catalogo();
CREATE TRIGGER itens_catalogo_del AFTER DELETE ON itens FOR EACH ROW WHEN (OLD.pai_id IS NOT NULL) EXECUTE FUNCTION app_itens_catalogo();

CREATE TRIGGER item_precos_catalogo_ins AFTER INSERT ON item_precos FOR EACH ROW EXECUTE FUNCTION app_catalogo_filho();
CREATE TRIGGER item_precos_catalogo_upd AFTER UPDATE ON item_precos FOR EACH ROW WHEN (OLD.valor IS DISTINCT FROM NEW.valor) EXECUTE FUNCTION app_catalogo_filho();
CREATE TRIGGER item_precos_catalogo_del AFTER DELETE ON item_precos FOR EACH ROW EXECUTE FUNCTION app_catalogo_filho();
CREATE TRIGGER item_lojas_catalogo_ins AFTER INSERT ON item_lojas FOR EACH ROW EXECUTE FUNCTION app_catalogo_filho();
CREATE TRIGGER item_lojas_catalogo_upd AFTER UPDATE ON item_lojas FOR EACH ROW WHEN (OLD.atual IS DISTINCT FROM NEW.atual) EXECUTE FUNCTION app_catalogo_filho();
CREATE TRIGGER item_lojas_catalogo_del AFTER DELETE ON item_lojas FOR EACH ROW EXECUTE FUNCTION app_catalogo_filho();

CREATE TRIGGER grupos_produtos_catalogo AFTER UPDATE ON grupos_produtos FOR EACH ROW
  WHEN (OLD.nome IS DISTINCT FROM NEW.nome OR OLD.campo_sem_estoque IS DISTINCT FROM NEW.campo_sem_estoque) EXECUTE FUNCTION app_catalogo_grupo();
CREATE TRIGGER unidades_catalogo AFTER UPDATE ON unidades FOR EACH ROW WHEN (OLD.sigla IS DISTINCT FROM NEW.sigla) EXECUTE FUNCTION app_catalogo_unidade();

CREATE TRIGGER tabelas_preco_catalogo_ins AFTER INSERT OR DELETE ON tabelas_preco FOR EACH ROW EXECUTE FUNCTION app_catalogo_versao();
CREATE TRIGGER tabelas_preco_catalogo_upd AFTER UPDATE ON tabelas_preco FOR EACH ROW
  WHEN (OLD.nome IS DISTINCT FROM NEW.nome OR OLD.padrao IS DISTINCT FROM NEW.padrao OR OLD.ativo IS DISTINCT FROM NEW.ativo) EXECUTE FUNCTION app_catalogo_versao();
CREATE TRIGGER tabela_preco_lojas_catalogo AFTER INSERT OR DELETE ON tabela_preco_lojas FOR EACH ROW EXECUTE FUNCTION app_catalogo_versao();
CREATE TRIGGER campo_config_versao BEFORE UPDATE ON campo_config FOR EACH ROW WHEN (OLD.filtrar_estoque IS DISTINCT FROM NEW.filtrar_estoque) EXECUTE FUNCTION app_campo_config_versao();

-- +goose Down
DROP TRIGGER campo_config_versao ON campo_config;
DROP TRIGGER tabela_preco_lojas_catalogo ON tabela_preco_lojas;
DROP TRIGGER tabelas_preco_catalogo_upd ON tabelas_preco;
DROP TRIGGER tabelas_preco_catalogo_ins ON tabelas_preco;
DROP TRIGGER unidades_catalogo ON unidades;
DROP TRIGGER grupos_produtos_catalogo ON grupos_produtos;
DROP TRIGGER item_lojas_catalogo_del ON item_lojas;
DROP TRIGGER item_lojas_catalogo_upd ON item_lojas;
DROP TRIGGER item_lojas_catalogo_ins ON item_lojas;
DROP TRIGGER item_precos_catalogo_del ON item_precos;
DROP TRIGGER item_precos_catalogo_upd ON item_precos;
DROP TRIGGER item_precos_catalogo_ins ON item_precos;
DROP TRIGGER itens_catalogo_del ON itens;
DROP TRIGGER itens_catalogo_ins ON itens;
DROP TRIGGER itens_catalogo_upd ON itens;
CREATE TRIGGER itens_updated_at BEFORE UPDATE ON itens FOR EACH ROW EXECUTE FUNCTION app_toca_updated_at();
DROP FUNCTION app_campo_config_versao();
DROP FUNCTION app_catalogo_versao();
DROP FUNCTION app_catalogo_unidade();
DROP FUNCTION app_catalogo_grupo();
DROP FUNCTION app_catalogo_filho();
DROP FUNCTION app_itens_catalogo();
DROP FUNCTION app_catalogo_toca(uuid);
DROP FUNCTION app_xact_mais_antiga();
DROP INDEX itens_catalogo_idx;
CREATE INDEX itens_updated_idx ON itens (tenant_id, updated_at) WHERE pai_id IS NULL;
ALTER TABLE campo_config DROP COLUMN versao_catalogo;
ALTER TABLE itens DROP COLUMN catalogo_atualizado_em;
