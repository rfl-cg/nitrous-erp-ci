-- LINK-01: validade e cancelamento dos links públicos (orçamento/venda, DANFE, cotação do fornecedor e promoções). Uma tabela só,
-- usada pelo motor de platform/linkpublico: hash SHA-256 para achar o link, o token cifrado pelo cofre para a tela mostrá-lo de novo,
-- a validade contada do último envio e o cancelamento. O pacote do contador já tinha validade e versão nas próprias colunas
-- (link_expira/link_versao) e só passa a usar o prazo configurável.
--
-- Links já enviados não morrem no deploy: o prazo deles começa agora («legado»: a cotação não encurta pelo prazo de resposta).
-- O token antigo fica na coluna da tabela de origem até o primeiro uso, quando o motor o cifra e troca; o gatilho abaixo mantém o
-- hash em dia para quem ainda gravar na coluna (processo antigo durante o deploy, dados de teste).
--
-- Volta de imagem (PRODUCAO §13): a coluna token continua NOT NULL e UNIQUE. «Sem token em claro» é um marcador aleatório que
-- começa com «~» (app_token_vazio), que não abre link nenhum (a busca é pelo hash, e marcador não tem hash). Assim o código anterior
-- continua lendo pedidos, notas e cotações. Nas telas dele, o documento já cifrado mostra um endereço que não abre; o link já
-- enviado continua abrindo, porque a resolução pública é pelas funções app_link_* abaixo.
-- +goose Up
SET LOCAL lock_timeout = '10s';

CREATE TABLE links_publicos_validade (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  tipo       text NOT NULL CHECK (tipo IN ('pedido','nota','cotacao','pacote','promocao')),
  dias       integer NOT NULL CHECK (dias >= 7 AND dias <= CASE WHEN tipo = 'nota' THEN 1825 ELSE 365 END),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, tipo)
);
ALTER TABLE links_publicos_validade ENABLE ROW LEVEL SECURITY;
ALTER TABLE links_publicos_validade FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON links_publicos_validade USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

CREATE TABLE links_publicos (
  id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id             uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  pedido_id             uuid REFERENCES pedidos(id) ON DELETE CASCADE,
  nota_id               uuid REFERENCES notas_fiscais(id) ON DELETE CASCADE,
  cotacao_fornecedor_id uuid REFERENCES cotacao_fornecedores(id) ON DELETE CASCADE,
  campanha_id           uuid REFERENCES mk_campanhas(id) ON DELETE CASCADE,
  token_hash            text CHECK (char_length(token_hash) = 64),
  token_cifrado         bytea,
  renovado_em           timestamptz NOT NULL DEFAULT now(),
  expira_em             timestamptz,
  revogado_em           timestamptz,
  legado                boolean NOT NULL DEFAULT false,
  CHECK (num_nonnulls(pedido_id, nota_id, cotacao_fornecedor_id, campanha_id) = 1)
);
CREATE UNIQUE INDEX links_publicos_pedido ON links_publicos (tenant_id, pedido_id);
CREATE UNIQUE INDEX links_publicos_nota ON links_publicos (tenant_id, nota_id);
CREATE UNIQUE INDEX links_publicos_cotacao ON links_publicos (tenant_id, cotacao_fornecedor_id);
CREATE UNIQUE INDEX links_publicos_campanha ON links_publicos (tenant_id, campanha_id);
CREATE UNIQUE INDEX links_publicos_hash ON links_publicos (token_hash) WHERE token_hash IS NOT NULL;
ALTER TABLE links_publicos ENABLE ROW LEVEL SECURITY;
ALTER TABLE links_publicos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON links_publicos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- Dias de validade do tipo: o que a empresa gravou em Configurações ou o padrão.
-- +goose StatementBegin
CREATE FUNCTION app_link_dias(p_tenant uuid, p_tipo text) RETURNS integer LANGUAGE sql STABLE AS $$
  SELECT coalesce((SELECT v.dias FROM links_publicos_validade v WHERE v.tenant_id = p_tenant AND v.tipo = p_tipo),
    CASE p_tipo WHEN 'nota' THEN 365 WHEN 'promocao' THEN 365 WHEN 'cotacao' THEN 30 ELSE 90 END)
$$;
-- +goose StatementEnd

-- «Vale até dd/mm» é o dia inteiro em Brasília: o instante vira a meia-noite que encerra o dia dele.
CREATE FUNCTION app_fim_do_dia(t timestamptz) RETURNS timestamptz LANGUAGE sql STABLE AS $$
  SELECT (date_trunc('day', (t - interval '1 microsecond') AT TIME ZONE 'America/Sao_Paulo') + interval '1 day') AT TIME ZONE 'America/Sao_Paulo' $$;

-- Até quando o link vale. Orçamento: nunca antes do fim do dia da validade do próprio orçamento. Cotação: até o fim do prazo de
-- resposta, quando ele é posterior ao último envio (no link antigo, o que for maior).
-- +goose StatementBegin
CREATE FUNCTION app_link_vence(l links_publicos) RETURNS timestamptz LANGUAGE sql STABLE AS $$
  SELECT app_fim_do_dia(CASE
    WHEN l.pedido_id IS NOT NULL THEN greatest(l.expira_em,
      (SELECT (p.validade_ate + 1)::timestamp AT TIME ZONE 'America/Sao_Paulo' FROM pedidos p WHERE p.id = l.pedido_id))
    WHEN l.cotacao_fornecedor_id IS NOT NULL THEN coalesce(
      (SELECT CASE WHEN l.legado THEN greatest(l.expira_em, x.fim) WHEN x.fim > l.renovado_em THEN x.fim END
         FROM (SELECT (c.prazo + 1)::timestamp AT TIME ZONE 'America/Sao_Paulo' AS fim
                 FROM cotacao_fornecedores f JOIN cotacoes c ON c.id = f.cotacao_id WHERE f.id = l.cotacao_fornecedor_id) x),
      l.expira_em)
    ELSE l.expira_em END)
$$;
-- +goose StatementEnd

-- O marcador de «sem token em claro» e como lê-lo (vazio).
CREATE FUNCTION app_token_vazio() RETURNS text LANGUAGE sql VOLATILE AS $$ SELECT '~' || replace(gen_random_uuid()::text, '-', '') $$;
CREATE FUNCTION app_token_claro(t text) RETURNS text LANGUAGE sql IMMUTABLE AS $$ SELECT CASE WHEN left(t, 1) = '~' THEN '' ELSE coalesce(t, '') END $$;

INSERT INTO links_publicos (tenant_id, pedido_id, token_hash, expira_em, legado)
  SELECT tenant_id, id, encode(sha256(convert_to(token, 'UTF8')), 'hex'), now() + interval '90 days', true FROM pedidos WHERE app_token_claro(token) <> '';
INSERT INTO links_publicos (tenant_id, nota_id, token_hash, expira_em, legado)
  SELECT tenant_id, id, encode(sha256(convert_to(token, 'UTF8')), 'hex'), now() + interval '365 days', true FROM notas_fiscais WHERE app_token_claro(token) <> '';
INSERT INTO links_publicos (tenant_id, cotacao_fornecedor_id, token_hash, expira_em, legado)
  SELECT tenant_id, id, encode(sha256(convert_to(token, 'UTF8')), 'hex'), now() + interval '30 days', true FROM cotacao_fornecedores WHERE app_token_claro(token) <> '';

-- Gravar NULL (ou não informar o token) grava o marcador: o código novo nunca deixa a coluna sem valor.
-- +goose StatementBegin
CREATE FUNCTION links_publicos_sem_token() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  NEW.token := app_token_vazio();
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER pedidos_token_vazio BEFORE INSERT OR UPDATE OF token ON pedidos FOR EACH ROW WHEN (NEW.token IS NULL) EXECUTE FUNCTION links_publicos_sem_token();
CREATE TRIGGER notas_fiscais_token_vazio BEFORE INSERT OR UPDATE OF token ON notas_fiscais FOR EACH ROW WHEN (NEW.token IS NULL) EXECUTE FUNCTION links_publicos_sem_token();
CREATE TRIGGER cotacao_fornecedores_token_vazio BEFORE INSERT OR UPDATE OF token ON cotacao_fornecedores FOR EACH ROW WHEN (NEW.token IS NULL) EXECUTE FUNCTION links_publicos_sem_token();

-- Quem gravar o token na coluna antiga ganha o hash (e um link novo, se o anterior estava cancelado).
-- +goose StatementBegin
CREATE FUNCTION links_publicos_do_token() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE h text := encode(sha256(convert_to(NEW.token, 'UTF8')), 'hex');
BEGIN
  IF TG_TABLE_NAME = 'pedidos' THEN
    INSERT INTO links_publicos (tenant_id, pedido_id, token_hash, expira_em)
      VALUES (NEW.tenant_id, NEW.id, h, now() + make_interval(days => app_link_dias(NEW.tenant_id, 'pedido')))
      ON CONFLICT (tenant_id, pedido_id) DO UPDATE SET token_hash = EXCLUDED.token_hash, token_cifrado = NULL, revogado_em = NULL,
        legado = false, renovado_em = now(), expira_em = EXCLUDED.expira_em;
  ELSIF TG_TABLE_NAME = 'notas_fiscais' THEN
    INSERT INTO links_publicos (tenant_id, nota_id, token_hash, expira_em)
      VALUES (NEW.tenant_id, NEW.id, h, now() + make_interval(days => app_link_dias(NEW.tenant_id, 'nota')))
      ON CONFLICT (tenant_id, nota_id) DO UPDATE SET token_hash = EXCLUDED.token_hash, token_cifrado = NULL, revogado_em = NULL,
        legado = false, renovado_em = now(), expira_em = EXCLUDED.expira_em;
  ELSE
    INSERT INTO links_publicos (tenant_id, cotacao_fornecedor_id, token_hash, expira_em)
      VALUES (NEW.tenant_id, NEW.id, h, now() + make_interval(days => app_link_dias(NEW.tenant_id, 'cotacao')))
      ON CONFLICT (tenant_id, cotacao_fornecedor_id) DO UPDATE SET token_hash = EXCLUDED.token_hash, token_cifrado = NULL, revogado_em = NULL,
        legado = false, renovado_em = now(), expira_em = EXCLUDED.expira_em;
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER pedidos_link AFTER INSERT OR UPDATE OF token ON pedidos FOR EACH ROW WHEN (app_token_claro(NEW.token) <> '') EXECUTE FUNCTION links_publicos_do_token();
CREATE TRIGGER notas_fiscais_link AFTER INSERT OR UPDATE OF token ON notas_fiscais FOR EACH ROW WHEN (app_token_claro(NEW.token) <> '') EXECUTE FUNCTION links_publicos_do_token();
CREATE TRIGGER cotacao_fornecedores_link AFTER INSERT OR UPDATE OF token ON cotacao_fornecedores FOR EACH ROW WHEN (app_token_claro(NEW.token) <> '') EXECUTE FUNCTION links_publicos_do_token();

-- O prazo do DANFE conta da autorização (ou da emissão em contingência), não do rascunho em que o link nasceu.
-- +goose StatementBegin
CREATE FUNCTION links_publicos_da_autorizacao() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  UPDATE links_publicos SET renovado_em = now(), legado = false,
    expira_em = greatest(expira_em, now() + make_interval(days => app_link_dias(NEW.tenant_id, 'nota')))
    WHERE tenant_id = NEW.tenant_id AND nota_id = NEW.id AND revogado_em IS NULL;
  RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER notas_fiscais_link_autorizacao AFTER UPDATE OF status, contingencia_em ON notas_fiscais FOR EACH ROW
  WHEN ((NEW.status = 'autorizada' AND OLD.status IS DISTINCT FROM NEW.status) OR (NEW.contingencia_em IS NOT NULL AND OLD.contingencia_em IS NULL))
  EXECUTE FUNCTION links_publicos_da_autorizacao();

-- Cifrar e apagar o token antigo não é uma edição do documento: a versão (updated_at) não anda quando só o token muda.
DROP TRIGGER pedidos_updated_at ON pedidos;
CREATE TRIGGER pedidos_updated_at BEFORE UPDATE ON pedidos FOR EACH ROW
  WHEN (OLD.* IS DISTINCT FROM NEW.* AND NOT (OLD.token IS DISTINCT FROM NEW.token AND to_jsonb(OLD) - 'token' = to_jsonb(NEW) - 'token'))
  EXECUTE FUNCTION app_avanca_versao_edicao();
DROP TRIGGER notas_fiscais_updated_at ON notas_fiscais;
CREATE TRIGGER notas_fiscais_updated_at BEFORE UPDATE ON notas_fiscais FOR EACH ROW
  WHEN (NOT (OLD.token IS DISTINCT FROM NEW.token AND to_jsonb(OLD) - 'token' = to_jsonb(NEW) - 'token'))
  EXECUTE FUNCTION app_avanca_versao_edicao();

-- A leitura sem empresa passa a ser pelo hash e respeita validade e cancelamento. Mesmas assinaturas e mesmos GRANTs (0038).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_link_documento(p_tabela text, p_token text) RETURNS TABLE (tenant_id uuid, id uuid)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE h text;
BEGIN
  IF p_token IS NULL OR p_token = '' THEN RETURN; END IF;
  h := encode(sha256(convert_to(p_token, 'UTF8')), 'hex');
  IF p_tabela = 'pedidos' THEN
    RETURN QUERY SELECT t.tenant_id, t.id FROM links_publicos l JOIN pedidos t ON t.id = l.pedido_id
      WHERE l.token_hash = h AND l.revogado_em IS NULL AND app_link_vence(l) > now() AND t.deleted_at IS NULL;
  ELSIF p_tabela = 'notas_fiscais' THEN
    RETURN QUERY SELECT t.tenant_id, t.id FROM links_publicos l JOIN notas_fiscais t ON t.id = l.nota_id
      WHERE l.token_hash = h AND l.revogado_em IS NULL AND app_link_vence(l) > now() AND t.deleted_at IS NULL;
  END IF;
END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_link_cotacao(p_token text) RETURNS TABLE (tenant_id uuid, id uuid, nome text)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  IF p_token IS NULL OR p_token = '' THEN RETURN; END IF;
  RETURN QUERY SELECT f.tenant_id, f.id, p.nome FROM links_publicos l JOIN cotacao_fornecedores f ON f.id = l.cotacao_fornecedor_id
    JOIN pessoas p ON p.id = f.fornecedor_id JOIN cotacoes c ON c.id = f.cotacao_id
    WHERE l.token_hash = encode(sha256(convert_to(p_token, 'UTF8')), 'hex') AND l.revogado_em IS NULL AND app_link_vence(l) > now() AND c.deleted_at IS NULL;
END $$;
-- +goose StatementEnd

-- Início da regra: as promoções enviadas antes disto (link assinado, sem linha no banco) contam o prazo daqui.
-- +goose StatementBegin
DO $$
BEGIN
  EXECUTE format('CREATE FUNCTION app_links_implantados_em() RETURNS timestamptz LANGUAGE sql IMMUTABLE AS %L', format('SELECT %L::timestamptz', now()));
END $$;
-- +goose StatementEnd

-- +goose Down
-- A volta de imagem (PRODUCAO §13) NÃO roda este Down. Ele apaga links_publicos, que guarda os links já cifrados: eles deixariam
-- de abrir sem como recuperar, então o Down para se houver algum. Para rodá-lo mesmo assim, apague antes as linhas, sabendo que
-- esses links morrem. Os tokens ainda em texto continuam valendo; cancelamentos e prazos deixam de existir.
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM links_publicos WHERE token_cifrado IS NOT NULL) THEN
    RAISE EXCEPTION 'link-01: há links cifrados que este Down apagaria; volte só a imagem (o código anterior lê este esquema)';
  END IF;
END $$;
-- +goose StatementEnd
DROP FUNCTION app_links_implantados_em();
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_link_documento(p_tabela text, p_token text) RETURNS TABLE (tenant_id uuid, id uuid)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  IF p_token IS NULL OR p_token = '' THEN RETURN; END IF;
  IF p_tabela = 'pedidos' THEN
    RETURN QUERY SELECT t.tenant_id, t.id FROM pedidos t WHERE t.token = p_token AND t.deleted_at IS NULL;
  ELSIF p_tabela = 'notas_fiscais' THEN
    RETURN QUERY SELECT t.tenant_id, t.id FROM notas_fiscais t WHERE t.token = p_token AND t.deleted_at IS NULL;
  END IF;
END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_link_cotacao(p_token text) RETURNS TABLE (tenant_id uuid, id uuid, nome text)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  IF p_token IS NULL OR p_token = '' THEN RETURN; END IF;
  RETURN QUERY SELECT f.tenant_id, f.id, p.nome FROM cotacao_fornecedores f JOIN pessoas p ON p.id = f.fornecedor_id
    JOIN cotacoes c ON c.id = f.cotacao_id WHERE f.token = p_token AND c.deleted_at IS NULL;
END $$;
-- +goose StatementEnd
DROP TRIGGER pedidos_token_vazio ON pedidos;
DROP TRIGGER notas_fiscais_token_vazio ON notas_fiscais;
DROP TRIGGER cotacao_fornecedores_token_vazio ON cotacao_fornecedores;
DROP FUNCTION links_publicos_sem_token();
DROP TRIGGER notas_fiscais_link_autorizacao ON notas_fiscais;
DROP FUNCTION links_publicos_da_autorizacao();
DROP TRIGGER pedidos_link ON pedidos;
DROP TRIGGER notas_fiscais_link ON notas_fiscais;
DROP TRIGGER cotacao_fornecedores_link ON cotacao_fornecedores;
DROP FUNCTION links_publicos_do_token();
DROP TRIGGER pedidos_updated_at ON pedidos;
CREATE TRIGGER pedidos_updated_at BEFORE UPDATE ON pedidos FOR EACH ROW WHEN (OLD.* IS DISTINCT FROM NEW.*) EXECUTE FUNCTION app_avanca_versao_edicao();
DROP TRIGGER notas_fiscais_updated_at ON notas_fiscais;
CREATE TRIGGER notas_fiscais_updated_at BEFORE UPDATE ON notas_fiscais FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();
DROP FUNCTION app_link_vence(links_publicos);
DROP FUNCTION app_fim_do_dia(timestamptz);
DROP FUNCTION app_link_dias(uuid, text);
DROP TABLE links_publicos;
DROP TABLE links_publicos_validade;
DROP FUNCTION app_token_claro(text);
DROP FUNCTION app_token_vazio();
