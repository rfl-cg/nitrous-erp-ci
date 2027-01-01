-- +goose Up
-- Decisão do Rafael (11/11/2026): o PDV (balcão, caixas, balanças) e as Ordens de serviço saem do programa.
-- Esta migration apaga as tabelas, colunas, restrições, permissões e funções dessas duas áreas.
-- Documentos já gravados não são apagados em silêncio: se existir OS, caixa, venda de balcão, venda em espera,
-- lançamento de caixa ou movimento de estoque de OS, a migration para com uma mensagem clara.
-- Só cadastros e configurações (situações, mensagens e balanças, códigos de balança, campos extras e anexos de OS) saem junto.

-- +goose StatementBegin
DO $$
DECLARE
  n bigint;
BEGIN
  SELECT count(*) INTO n FROM ordens_servico;
  IF n > 0 THEN
    RAISE EXCEPTION 'Existem % ordens de serviço gravadas. Remoção do PDV e das OS cancelada: exporte ou apague esses documentos antes de aplicar a migration 0043.', n;
  END IF;
  SELECT count(*) INTO n FROM caixas;
  IF n > 0 THEN
    RAISE EXCEPTION 'Existem % caixas do PDV gravados. Remoção do PDV e das OS cancelada: exporte ou apague esses documentos antes de aplicar a migration 0043.', n;
  END IF;
  SELECT count(*) INTO n FROM pedidos WHERE origem = 'balcao' OR em_espera OR caixa_id IS NOT NULL;
  IF n > 0 THEN
    RAISE EXCEPTION 'Existem % vendas de balcão (PDV) ou em espera gravadas. Remoção do PDV e das OS cancelada: exporte ou apague esses documentos antes de aplicar a migration 0043.', n;
  END IF;
  SELECT count(*) INTO n FROM lancamentos WHERE origem = 'caixa';
  IF n > 0 THEN
    RAISE EXCEPTION 'Existem % lançamentos financeiros de caixa do PDV. Remoção do PDV e das OS cancelada: exporte ou apague esses lançamentos antes de aplicar a migration 0043.', n;
  END IF;
  SELECT count(*) INTO n FROM estoque_movimentos WHERE origem IN ('os', 'estorno_os');
  IF n > 0 THEN
    RAISE EXCEPTION 'Existem % movimentos de estoque de ordens de serviço. Remoção do PDV e das OS cancelada: exporte ou apague esses movimentos antes de aplicar a migration 0043.', n;
  END IF;
END $$;
-- +goose StatementEnd

-- ---------- Ordens de serviço ----------

-- O link público não resolve mais o token de OS (a função é a da 0038; CREATE OR REPLACE conserva o GRANT ao nitrous_sys).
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

-- A assinatura passa a valer só para pedido (orçamento e venda).
DELETE FROM assinaturas WHERE os_id IS NOT NULL;
ALTER TABLE assinaturas DROP COLUMN os_id;
ALTER TABLE assinaturas ALTER COLUMN pedido_id SET NOT NULL;
ALTER TABLE assinaturas DROP CONSTRAINT assinaturas_etapa_check;
ALTER TABLE assinaturas ADD CONSTRAINT assinaturas_etapa_check CHECK (etapa IN ('orcamento','venda'));

DROP TABLE os_envios, os_parcelas, os_itens, os_tecnicos, os_equipamentos, ordens_servico, os_situacoes, os_mensagens, os_config;
DROP FUNCTION app_seed_os(uuid);

DELETE FROM campos_extras WHERE entidade = 'os';
DELETE FROM anexos WHERE entidade = 'os';
DELETE FROM contadores WHERE entidade LIKE 'os:%';

ALTER TABLE campos_extras DROP CONSTRAINT campos_extras_entidade_check;
ALTER TABLE campos_extras ADD CONSTRAINT campos_extras_entidade_check
  CHECK (entidade IN ('cliente','fornecedor','transportadora','funcionario','produto','servico','compra','cotacao','orcamento','venda','lancamento'));

-- ---------- PDV / Balcão ----------

ALTER TABLE devolucoes DROP COLUMN caixa_id;
ALTER TABLE pedidos DROP COLUMN caixa_id, DROP COLUMN troco, DROP COLUMN em_espera, DROP COLUMN origem;
DROP INDEX pedidos_chave_idempotencia;
ALTER TABLE pedidos DROP COLUMN chave_idempotencia;
ALTER TABLE pedido_parcelas DROP COLUMN pagamento;

DROP INDEX itens_codigo_balanca_uq;
ALTER TABLE itens DROP COLUMN codigo_balanca, DROP COLUMN vende_pdv;
ALTER TABLE formas_pagamento DROP COLUMN disponivel_pdv;

DROP TABLE caixa_movimentos, caixas, balancas;
DELETE FROM contadores WHERE entidade LIKE 'caixa:%';

-- O estoque não registra mais movimentos de OS; o financeiro não tem mais lançamentos de caixa.
ALTER TABLE estoque_movimentos DROP CONSTRAINT estoque_movimentos_origem_check;
ALTER TABLE estoque_movimentos ADD CONSTRAINT estoque_movimentos_origem_check
  CHECK (origem IN ('saldo_inicial','cadastro','ajuste','zerar','transferencia','compra','estorno_compra','venda','estorno_venda','devolucao','migracao'));

ALTER TABLE lancamentos DROP CONSTRAINT lancamentos_origem_check;
ALTER TABLE lancamentos ADD CONSTRAINT lancamentos_origem_check
  CHECK (origem IN ('manual','venda','compra','transferencia','conta_fixa','devolucao','nota'));

-- Configurações guardadas em jsonb que só faziam sentido no PDV.
UPDATE vendas_config SET config = config - 'emitir_nfce' - 'pix_pdv' - 'sempre_vendedor' - 'sempre_cliente' - 'adicionar_auto' - 'fotos_carrinho' - 'balanca_id';
UPDATE estoque_config SET config = config - 'saida_lote_pdv';

-- ---------- Permissões ----------
-- os.* e vendas.balcao.vender deixam de existir no catálogo: saem também dos grupos de acesso já gravados.
UPDATE grupos_acesso
SET permissoes = ARRAY(SELECT p FROM unnest(permissoes) AS p WHERE p NOT LIKE 'os.%' AND p <> 'vendas.balcao.vender')
WHERE EXISTS (SELECT 1 FROM unnest(permissoes) AS p WHERE p LIKE 'os.%' OR p = 'vendas.balcao.vender');

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
  RAISE EXCEPTION 'migration irreversível: PDV e OS foram removidos por decisão do Rafael em 11/11/2026';
END $$;
-- +goose StatementEnd
