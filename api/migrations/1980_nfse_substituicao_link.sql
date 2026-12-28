-- nfse-55: substituição de NFS-e (desligada por loja, só o administrador liga) e link público do DANFSe pelo motor do LINK-01.
--
-- Substituição (padrão nacional): uma nova DPS com o grupo subst (chave da substituída, cMotivo de TSCodJustSubst e xMotivo); a
-- Sefin gera o cancelamento por substituição da nota original. A substituta é um rascunho ligado à original por substitui_id; o
-- índice deixa uma só substituta viva por original. Ela só herda a venda e a conta a receber quando é autorizada, na mesma
-- transação que cancela a original (os índices de «uma NFS-e ativa por venda/conta» continuam valendo).
--
-- Volta de imagem (PRODUCAO §13): as colunas novas têm padrão e o código anterior não as lê.
-- +goose Up
SET LOCAL lock_timeout = '10s';

ALTER TABLE nfse_lojas ADD COLUMN substituicao boolean NOT NULL DEFAULT false;

ALTER TABLE notas_servico
  ADD COLUMN substitui_id uuid REFERENCES notas_servico(id) ON DELETE SET NULL,
  ADD COLUMN substituicao_motivo text NOT NULL DEFAULT '' CHECK (substituicao_motivo IN ('','01','02','03','04','05','99')),
  ADD COLUMN substituicao_justificativa text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX notas_servico_substituta_uq ON notas_servico (tenant_id, substitui_id)
  WHERE substitui_id IS NOT NULL AND deleted_at IS NULL AND status NOT IN ('cancelada','denegada');
CREATE INDEX notas_servico_substitui_idx ON notas_servico (tenant_id, substitui_id) WHERE substitui_id IS NOT NULL;

-- Volta de imagem: o código anterior não conhece substitui_id e emitiria o rascunho da substituta SEM o grupo «subst», criando uma
-- segunda NFS-e sem cancelar a original. Ele grava «enviando» e a DPS num só UPDATE, antes do envio: a regra aborta esse UPDATE e nada
-- chega à Sefin. O código atual sempre escreve <subst> na DPS da substituta.
ALTER TABLE notas_servico ADD CONSTRAINT notas_servico_substituta_com_subst
  CHECK (substitui_id IS NULL OR status <> 'enviando' OR coalesce(xml_dps, '') LIKE '%<subst>%');

-- Link público da NFS-e: a mesma tabela dos outros links, sem coluna de token na nota (o token fica só cifrado na linha do link,
-- criado quando a pessoa pede). O prazo é o mesmo do DANFE ('nota'), resolvido pelo motor.
ALTER TABLE links_publicos ADD COLUMN nota_servico_id uuid REFERENCES notas_servico(id) ON DELETE CASCADE;
ALTER TABLE links_publicos DROP CONSTRAINT links_publicos_check;
ALTER TABLE links_publicos ADD CONSTRAINT links_publicos_check CHECK (num_nonnulls(pedido_id, nota_id, cotacao_fornecedor_id, campanha_id, nota_servico_id) = 1);
CREATE UNIQUE INDEX links_publicos_nota_servico ON links_publicos (tenant_id, nota_servico_id);

SELECT app_fk_tenant();

-- A leitura sem empresa ganha a NFS-e. Mesma assinatura e mesmos GRANTs (0038).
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
  ELSIF p_tabela = 'notas_servico' THEN
    RETURN QUERY SELECT t.tenant_id, t.id FROM links_publicos l JOIN notas_servico t ON t.id = l.nota_servico_id
      WHERE l.token_hash = h AND l.revogado_em IS NULL AND app_link_vence(l) > now() AND t.deleted_at IS NULL;
  END IF;
END $$;
-- +goose StatementEnd

-- Construção civil (grupo serv/obra da DPS): opção por loja, desligada por padrão, e os dados na nota (NULL = sem obra).
ALTER TABLE nfse_lojas ADD COLUMN obra boolean NOT NULL DEFAULT false;
ALTER TABLE notas_servico ADD COLUMN obra jsonb;

-- +goose Down
ALTER TABLE notas_servico DROP COLUMN obra;
ALTER TABLE nfse_lojas DROP COLUMN obra;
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
DELETE FROM links_publicos WHERE nota_servico_id IS NOT NULL;
ALTER TABLE links_publicos DROP CONSTRAINT links_publicos_check;
ALTER TABLE links_publicos DROP COLUMN nota_servico_id;
ALTER TABLE links_publicos ADD CONSTRAINT links_publicos_check CHECK (num_nonnulls(pedido_id, nota_id, cotacao_fornecedor_id, campanha_id) = 1);
ALTER TABLE notas_servico DROP CONSTRAINT notas_servico_substituta_com_subst;
ALTER TABLE notas_servico DROP COLUMN substitui_id, DROP COLUMN substituicao_motivo, DROP COLUMN substituicao_justificativa;
ALTER TABLE nfse_lojas DROP COLUMN substituicao;
