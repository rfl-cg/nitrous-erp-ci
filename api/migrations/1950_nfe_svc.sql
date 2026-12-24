-- svc-55: NF-e pelo servidor de contingência (SVC-AN/SVC-RS, NT 2013.007). Chave por empresa, desligada por padrão.
-- A NF-e normal enviada sem resposta e substituída pela SVC fica guardada (ligada pela contingencia_substituta_id) e não conta
-- mais como a nota ativa da transferência nem da devolução, como o índice por pedido já fazia desde a 0033.
-- +goose Up
ALTER TABLE tenant_config ADD COLUMN nfe_svc boolean NOT NULL DEFAULT false;

DROP INDEX notas_fiscais_transferencia_ativa_uq;
CREATE UNIQUE INDEX notas_fiscais_transferencia_ativa_uq
  ON notas_fiscais (tenant_id, transferencia_id)
  WHERE transferencia_id IS NOT NULL AND deleted_at IS NULL AND status NOT IN ('cancelada', 'denegada', 'inutilizada') AND contingencia_substituta_id IS NULL;

DROP INDEX nota_devolucao_venda_ativa;
CREATE UNIQUE INDEX nota_devolucao_venda_ativa ON notas_fiscais (tenant_id, devolucao_venda_id)
  WHERE devolucao_venda_id IS NOT NULL AND deleted_at IS NULL AND status NOT IN ('cancelada','denegada','inutilizada') AND contingencia_substituta_id IS NULL;

DROP INDEX nota_devolucao_compra_ativa;
CREATE UNIQUE INDEX nota_devolucao_compra_ativa ON notas_fiscais (tenant_id, devolucao_compra_id)
  WHERE devolucao_compra_id IS NOT NULL AND deleted_at IS NULL AND status NOT IN ('cancelada','denegada','inutilizada') AND contingencia_substituta_id IS NULL;

-- Conciliação automática das tentativas substituídas sem conclusão (job da consulta agendada): a hora da última conferência faz a
-- fila girar. A leitura entre empresas é uma função SECURITY DEFINER (padrão da 0040): o nitrous_sys não lê as notas.
ALTER TABLE notas_fiscais ADD COLUMN svc_conferida_em timestamptz;
-- +goose StatementBegin
CREATE FUNCTION app_svc_pendentes(p_limite int) RETURNS TABLE (o_tenant uuid, o_nota uuid, o_loja uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT tenant_id, id, loja_id FROM notas_fiscais n
  WHERE modelo = 55 AND emissao_incerta AND status IN ('rascunho', 'rejeitada') AND deleted_at IS NULL
    AND (contingencia_substituta_id IS NOT NULL OR (forma_emissao IN (6, 7) AND EXISTS (SELECT 1 FROM notas_fiscais o
      WHERE o.tenant_id = n.tenant_id AND o.contingencia_substituta_id = n.id AND o.status = 'autorizada' AND o.deleted_at IS NULL)))
  ORDER BY svc_conferida_em NULLS FIRST, updated_at, id LIMIT p_limite
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_svc_pendentes(int) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_svc_pendentes(int) TO nitrous_sys;

-- +goose Down
DROP FUNCTION app_svc_pendentes(int);
ALTER TABLE notas_fiscais DROP COLUMN svc_conferida_em;
DROP INDEX nota_devolucao_compra_ativa;
CREATE UNIQUE INDEX nota_devolucao_compra_ativa ON notas_fiscais (tenant_id, devolucao_compra_id)
  WHERE devolucao_compra_id IS NOT NULL AND deleted_at IS NULL AND status NOT IN ('cancelada','denegada','inutilizada');
DROP INDEX nota_devolucao_venda_ativa;
CREATE UNIQUE INDEX nota_devolucao_venda_ativa ON notas_fiscais (tenant_id, devolucao_venda_id)
  WHERE devolucao_venda_id IS NOT NULL AND deleted_at IS NULL AND status NOT IN ('cancelada','denegada','inutilizada');
DROP INDEX notas_fiscais_transferencia_ativa_uq;
CREATE UNIQUE INDEX notas_fiscais_transferencia_ativa_uq
  ON notas_fiscais (tenant_id, transferencia_id)
  WHERE transferencia_id IS NOT NULL AND deleted_at IS NULL AND status NOT IN ('cancelada', 'denegada', 'inutilizada');
ALTER TABLE tenant_config DROP COLUMN nfe_svc;
