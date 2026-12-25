-- +goose Up
-- CRM-G10: entrada de leads. O lead é a MESMA ficha da prospecção (Rafael, 02/12): a ficha ganha a origem (campo, formulário
-- público, WhatsApp, planilha, API) e os dados que um lead traz sem ninguém ter ido à loja: e-mail, cidade/UF, recado e o
-- consentimento do formulário (LGPD). Lead não tem foto da fachada nem ponto no mapa: foto vazia e lat/lng 0 (a mesma marca que a
-- anonimização já usa); o mapa e a conferência de 50 m ignoram o ponto 0,0.
ALTER TABLE prospeccoes
  ADD COLUMN origem text NOT NULL DEFAULT 'campo' CHECK (origem IN ('campo', 'formulario', 'whatsapp', 'planilha', 'api')),
  ADD COLUMN email text NOT NULL DEFAULT '' CHECK (length(email) <= 254),
  ADD COLUMN cidade text NOT NULL DEFAULT '' CHECK (length(cidade) <= 100),
  ADD COLUMN uf text NOT NULL DEFAULT '' CHECK (length(uf) <= 2),
  ADD COLUMN mensagem text NOT NULL DEFAULT '' CHECK (length(mensagem) <= 1000),
  ADD COLUMN consentimento_em timestamptz;
ALTER TABLE prospeccoes ALTER COLUMN lat SET DEFAULT 0, ALTER COLUMN lng SET DEFAULT 0, ALTER COLUMN porte SET DEFAULT 'P',
  ALTER COLUMN foto SET DEFAULT ''::bytea;
ALTER TABLE prospeccoes DROP CONSTRAINT prospeccoes_foto_check;
ALTER TABLE prospeccoes ADD CONSTRAINT prospeccoes_foto_check CHECK (octet_length(foto) = 0 OR octet_length(foto) BETWEEN 3 AND 409600);

-- Conferência de repetido (telefone pelos 8 últimos dígitos, como a caixa de conversas; e-mail em minúsculas).
CREATE INDEX prospeccoes_fone_idx ON prospeccoes (tenant_id, (right(regexp_replace(telefone, '\D', '', 'g'), 8))) WHERE telefone <> '';
CREATE INDEX prospeccoes_email_idx ON prospeccoes (tenant_id, lower(email)) WHERE email <> '';
CREATE INDEX prospeccoes_origem_idx ON prospeccoes (tenant_id, origem, criado_em DESC);

ALTER TABLE prospeccao_eventos DROP CONSTRAINT prospeccao_eventos_tipo_check;
ALTER TABLE prospeccao_eventos ADD CONSTRAINT prospeccao_eventos_tipo_check
  CHECK (tipo IN ('criada', 'visita', 'sem_interesse', 'reaberta', 'encaminhada', 'convertida', 'contato_repetido', 'cliente_existente'));

-- Configuração da empresa (uma linha): a loja que recebe os leads, o formulário público (o link só existe como hash; o endereço
-- completo aparece uma vez, ao gerar) e se o contato novo no WhatsApp vira lead. Sem linha = tudo desligado.
CREATE TABLE leads_config (
  tenant_id          uuid PRIMARY KEY DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id            uuid REFERENCES lojas(id),
  formulario_ativo   boolean NOT NULL DEFAULT false,
  token_hash         bytea UNIQUE CHECK (token_hash IS NULL OR octet_length(token_hash) = 32),
  titulo             text NOT NULL DEFAULT '' CHECK (length(titulo) <= 80),
  texto              text NOT NULL DEFAULT '' CHECK (length(texto) <= 300),
  pedir_email        boolean NOT NULL DEFAULT true,
  pedir_endereco     boolean NOT NULL DEFAULT true,
  pedir_mensagem     boolean NOT NULL DEFAULT true,
  whatsapp_cria_lead boolean NOT NULL DEFAULT false,
  atualizado_em      timestamptz NOT NULL DEFAULT now(),
  CHECK (NOT (formulario_ativo OR whatsapp_cria_lead) OR loja_id IS NOT NULL),
  CHECK (NOT formulario_ativo OR token_hash IS NOT NULL)
);
CREATE INDEX leads_config_loja_fk_idx ON leads_config (tenant_id, loja_id);
ALTER TABLE leads_config ENABLE ROW LEVEL SECURITY;
ALTER TABLE leads_config FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON leads_config USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- O formulário público não tem login: o hash do link acha a empresa e a loja (como app_link_pesquisa). Link errado, revogado ou de
-- formulário desligado dão o mesmo resultado (nenhuma linha).
-- +goose StatementBegin
CREATE FUNCTION app_link_lead(p_hash bytea) RETURNS TABLE (tenant_id uuid, loja_id uuid)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  IF p_hash IS NULL OR octet_length(p_hash) <> 32 THEN RETURN; END IF;
  RETURN QUERY SELECT c.tenant_id, c.loja_id FROM leads_config c
    WHERE c.token_hash = p_hash AND c.formulario_ativo AND c.loja_id IS NOT NULL;
END $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_link_lead(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_link_lead(bytea) TO nitrous_sys;

SELECT app_fk_tenant();

-- +goose Down
REVOKE ALL ON FUNCTION app_link_lead(bytea) FROM nitrous_sys;
DROP FUNCTION app_link_lead(bytea);
DROP TABLE leads_config;
DELETE FROM prospeccao_eventos WHERE tipo IN ('contato_repetido', 'cliente_existente');
ALTER TABLE prospeccao_eventos DROP CONSTRAINT prospeccao_eventos_tipo_check;
ALTER TABLE prospeccao_eventos ADD CONSTRAINT prospeccao_eventos_tipo_check
  CHECK (tipo IN ('criada', 'visita', 'sem_interesse', 'reaberta', 'encaminhada', 'convertida'));
DROP INDEX prospeccoes_origem_idx;
DROP INDEX prospeccoes_email_idx;
DROP INDEX prospeccoes_fone_idx;
DELETE FROM prospeccoes WHERE origem <> 'campo';
ALTER TABLE prospeccoes DROP CONSTRAINT prospeccoes_foto_check;
ALTER TABLE prospeccoes ADD CONSTRAINT prospeccoes_foto_check CHECK (octet_length(foto) BETWEEN 3 AND 409600);
ALTER TABLE prospeccoes ALTER COLUMN foto DROP DEFAULT, ALTER COLUMN lat DROP DEFAULT, ALTER COLUMN lng DROP DEFAULT, ALTER COLUMN porte DROP DEFAULT;
ALTER TABLE prospeccoes DROP COLUMN consentimento_em, DROP COLUMN mensagem, DROP COLUMN uf, DROP COLUMN cidade, DROP COLUMN email, DROP COLUMN origem;
