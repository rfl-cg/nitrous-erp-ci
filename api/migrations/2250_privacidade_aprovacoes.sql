-- +goose Up
SET LOCAL lock_timeout = '10s';

-- lgpd-59: a anonimização (LGPD) alcança o módulo de aprovações. O texto do pedido e da alteração guardada leva o nome do cliente ou do
-- fornecedor; «pessoa_id» diz de quem é esse nome e «pessoa_antes_id», na troca, de quem é o nome que saiu. O documento sozinho não
-- basta: depois de salva a troca, ele já não aponta para quem saiu, e antes de salva ainda não aponta para quem entra.
ALTER TABLE aprovacoes ADD COLUMN pessoa_id uuid REFERENCES pessoas(id), ADD COLUMN pessoa_antes_id uuid REFERENCES pessoas(id);
-- «id»: a rotina de retenção apaga por ele as alterações guardadas que venceram (as 72 horas para pedir)
ALTER TABLE aprovacao_propostas ADD COLUMN pessoa_id uuid REFERENCES pessoas(id), ADD COLUMN pessoa_antes_id uuid REFERENCES pessoas(id),
  ADD COLUMN id uuid NOT NULL DEFAULT gen_random_uuid();

-- a mesclagem, a anonimização e a cópia do titular procuram por essas colunas
CREATE INDEX aprovacoes_pessoa_idx ON aprovacoes (tenant_id, pessoa_id) WHERE pessoa_id IS NOT NULL;
CREATE INDEX aprovacoes_pessoa_antes_idx ON aprovacoes (tenant_id, pessoa_antes_id) WHERE pessoa_antes_id IS NOT NULL;
CREATE INDEX aprovacao_propostas_pessoa_idx ON aprovacao_propostas (tenant_id, pessoa_id) WHERE pessoa_id IS NOT NULL;
CREATE INDEX aprovacao_propostas_pessoa_antes_idx ON aprovacao_propostas (tenant_id, pessoa_antes_id) WHERE pessoa_antes_id IS NOT NULL;

-- A pessoa do documento de um pedido de aprovação: o cliente da venda, o fornecedor da compra, a pessoa da conta.
-- +goose StatementBegin
CREATE FUNCTION app_pessoa_documento(tipo_alvo text, alvo uuid) RETURNS uuid LANGUAGE sql STABLE AS $$
 SELECT CASE tipo_alvo
  WHEN 'venda' THEN (SELECT cliente_id FROM pedidos WHERE id = alvo)
  WHEN 'compra' THEN (SELECT fornecedor_id FROM compras WHERE id = alvo)
  WHEN 'pagamento' THEN coalesce((SELECT pessoa_id FROM lancamentos WHERE id = alvo),
    (SELECT fornecedor_id FROM compras WHERE id = alvo), (SELECT cliente_id FROM creditos_cliente WHERE id = alvo))
 END
$$;
-- +goose StatementEnd

-- os pedidos que já existem. Na troca ainda não salva, a pessoa do documento é a que sairia.
UPDATE aprovacoes SET
  pessoa_id = CASE WHEN mudancas->'pessoa' IS NULL OR consumida_em IS NOT NULL THEN app_pessoa_documento(tipo, alvo_id) END,
  pessoa_antes_id = CASE WHEN mudancas->'pessoa' IS NOT NULL AND consumida_em IS NULL THEN app_pessoa_documento(tipo, alvo_id) END
WHERE tipo <> 'exportacao';

-- retenção das alterações guardadas: o nitrous_sys só enxerga e apaga as vencidas
GRANT SELECT (id, criada_em), DELETE ON aprovacao_propostas TO nitrous_sys;
CREATE POLICY sys_expurgo_ler ON aprovacao_propostas FOR SELECT TO nitrous_sys USING (criada_em < now() - interval '72 hours');
CREATE POLICY sys_expurgar ON aprovacao_propostas FOR DELETE TO nitrous_sys USING (criada_em < now() - interval '72 hours');

SELECT app_fk_tenant();

-- +goose Down
DROP POLICY IF EXISTS sys_expurgar ON aprovacao_propostas;
DROP POLICY IF EXISTS sys_expurgo_ler ON aprovacao_propostas;
REVOKE SELECT (id, criada_em), DELETE ON aprovacao_propostas FROM nitrous_sys;
DROP FUNCTION IF EXISTS app_pessoa_documento(text,uuid);
ALTER TABLE aprovacao_propostas DROP COLUMN IF EXISTS pessoa_id, DROP COLUMN IF EXISTS pessoa_antes_id, DROP COLUMN IF EXISTS id;
ALTER TABLE aprovacoes DROP COLUMN IF EXISTS pessoa_id, DROP COLUMN IF EXISTS pessoa_antes_id;
