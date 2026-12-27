-- +goose Up
-- OE-22b: marca explícita «cancela» na situação de pedido. Antes o cancelamento era deduzido pelo nome («Cancelada»/«Cancelado»)
-- em três regras (recusar assinatura, devolver o cupom); renomear a situação quebrava as três em silêncio.
-- Nenhuma tabela nova: a coluna herda a RLS (tenant_isolation) e o teste de isolamento de situacoes_pedido.
ALTER TABLE situacoes_pedido ADD COLUMN cancela boolean NOT NULL DEFAULT false;

-- Preenchimento: as situações de fábrica de cada empresa (mesmos nomes que a regra antiga comparava, sem diferenciar caixa).
UPDATE situacoes_pedido SET cancela = true WHERE lower(btrim(nome)) IN ('cancelada', 'cancelado');
-- Também as situações de venda criadas à mão que a regra antiga já tratava como cancelamento ao devolver o uso do cupom
-- (travadas, sem lançar estoque nem financeiro, não padrão). Efeito colateral aceito: passam a recusar a assinatura também.
UPDATE situacoes_pedido SET cancela = true
 WHERE etapa = 'venda' AND NOT permite_edicao AND NOT lanca_estoque AND NOT lanca_financeiro AND NOT padrao;

-- Empresa nova: a semente continua a de 0008 e depois marca as situações «Cancelada»/«Cancelado» que ela acabou de criar.
ALTER FUNCTION app_seed_vendas(uuid) RENAME TO app_seed_vendas_base;
-- +goose StatementBegin
CREATE FUNCTION app_seed_vendas(t uuid) RETURNS void LANGUAGE plpgsql AS $$
DECLARE nova boolean;
BEGIN
  nova := NOT EXISTS (SELECT 1 FROM situacoes_pedido WHERE tenant_id = t);
  PERFORM app_seed_vendas_base(t);
  IF nova THEN
    UPDATE situacoes_pedido SET cancela = true WHERE tenant_id = t AND lower(btrim(nome)) IN ('cancelada', 'cancelado');
  END IF;
END;
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION app_seed_vendas(uuid);
ALTER FUNCTION app_seed_vendas_base(uuid) RENAME TO app_seed_vendas;
ALTER TABLE situacoes_pedido DROP COLUMN cancela;
