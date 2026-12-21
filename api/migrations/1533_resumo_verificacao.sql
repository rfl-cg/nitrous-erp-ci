-- D-10: reconstrução geral, verificação dos resumos (painel e saldo das contas) e a chave que os liga por empresa.
--   SELECT resumo_reconstruir('<tenant>');   -- recalcula do zero os resumos de vendas, financeiro e saldos da empresa
--   SELECT * FROM resumo_divergencias('<tenant>');   -- vazio = resumo igual à soma direta; uma linha por diferença
--   SELECT resumo_ativar('<tenant>');   -- liga a leitura pelos resumos, só se não houver divergência
--   SELECT resumo_desativar('<tenant>');   -- volta a ler as tabelas de origem (os gatilhos continuam mantendo os resumos)
-- Use pelo comando `go run ./cmd/resumos` (ver docs/PRODUCAO.md). Só o dono do banco executa.
-- Os gatilhos (1530 a 1532) mantêm os resumos SEMPRE, mas o painel e o saldo das contas só os LEEM quando resumo_estado.ativo é verdadeiro
-- para a empresa. Sem linha em resumo_estado = desligado (o padrão, inclusive para empresa nova): os números saem das consultas de antes.
-- +goose Up
CREATE TABLE resumo_estado (
  tenant_id     uuid PRIMARY KEY REFERENCES tenants(id),
  ativo         boolean NOT NULL DEFAULT false,
  verificado_em timestamptz,
  ativado_em    timestamptz,
  atualizado_em timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE resumo_estado ENABLE ROW LEVEL SECURITY;
ALTER TABLE resumo_estado FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON resumo_estado USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
SELECT app_fk_tenant();

-- +goose StatementBegin
CREATE FUNCTION resumo_reconstruir(p_tenant uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  PERFORM resumo_vendas_reconstruir(p_tenant);
  PERFORM resumo_financeiro_reconstruir(p_tenant);
  PERFORM saldo_conta_reconstruir(p_tenant);
END $$;

CREATE FUNCTION resumo_divergencias(p_tenant uuid) RETURNS TABLE (tabela text, chave text, esperado text, atual text)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  -- instantâneo por pedido
  RETURN QUERY
    SELECT 'resumo_vendas_pedido'::text, coalesce(e.pedido_id, a.pedido_id)::text,
           (e.loja_id::text || '|' || e.vendedor_id::text || '|' || e.dia::text || '|' || e.total::text || '|' || e.custo::text || '|' || e.formas::text),
           (a.loja_id::text || '|' || a.vendedor_id::text || '|' || a.dia::text || '|' || a.total::text || '|' || a.custo::text || '|' || a.formas::text)
      FROM resumo_vendas_calcular(NULL, p_tenant) e
      FULL JOIN (SELECT * FROM resumo_vendas_pedido WHERE tenant_id = p_tenant) a ON a.pedido_id = e.pedido_id
     WHERE e.pedido_id IS NULL OR a.pedido_id IS NULL
        OR (e.loja_id, e.vendedor_id, e.dia, e.total, e.custo, e.formas) IS DISTINCT FROM (a.loja_id, a.vendedor_id, a.dia, a.total, a.custo, a.formas);
  -- vendas por dia
  RETURN QUERY
    SELECT 'resumo_vendas_dia'::text, concat_ws('|', coalesce(e.loja_id, a.loja_id), coalesce(e.dia, a.dia), coalesce(e.vendedor_id, a.vendedor_id)),
           concat_ws('|', e.qtd, e.total, e.custo), concat_ws('|', a.qtd, a.total, a.custo)
      FROM (SELECT x.loja_id, x.vendedor_id, x.dia, count(*)::int qtd, sum(x.total) total, sum(x.custo) custo FROM resumo_vendas_calcular(NULL, p_tenant) x GROUP BY 1, 2, 3) e
      FULL JOIN (SELECT * FROM resumo_vendas_dia WHERE tenant_id = p_tenant AND (qtd <> 0 OR total <> 0 OR custo <> 0)) a
        ON a.loja_id = e.loja_id AND a.vendedor_id = e.vendedor_id AND a.dia = e.dia
     WHERE (e.qtd, e.total, e.custo) IS DISTINCT FROM (a.qtd, a.total, a.custo);
  -- vendas por dia e forma
  RETURN QUERY
    SELECT 'resumo_vendas_dia_forma'::text, concat_ws('|', coalesce(e.loja_id, a.loja_id), coalesce(e.dia, a.dia), coalesce(e.vendedor_id, a.vendedor_id), coalesce(e.forma_id, a.forma_id)),
           e.valor::text, a.valor::text
      FROM (SELECT x.loja_id, x.vendedor_id, x.dia, f.key::uuid forma_id, sum(f.value::numeric) valor
              FROM resumo_vendas_calcular(NULL, p_tenant) x, jsonb_each_text(x.formas) f GROUP BY 1, 2, 3, 4 HAVING sum(f.value::numeric) <> 0) e
      FULL JOIN (SELECT * FROM resumo_vendas_dia_forma WHERE tenant_id = p_tenant AND valor <> 0) a
        ON a.loja_id = e.loja_id AND a.vendedor_id = e.vendedor_id AND a.dia = e.dia AND a.forma_id = e.forma_id
     WHERE e.valor IS DISTINCT FROM a.valor;
  -- financeiro por vencimento
  RETURN QUERY
    SELECT 'resumo_financeiro_dia'::text, concat_ws('|', coalesce(e.loja_id, a.loja_id), coalesce(e.tipo, a.tipo), coalesce(e.vencimento, a.vencimento), coalesce(e.quitado, a.quitado)),
           concat_ws('|', e.qtd, e.qtd_com_saldo, e.total, e.pago, e.saldo), concat_ws('|', a.qtd, a.qtd_com_saldo, a.total, a.pago, a.saldo)
      FROM (SELECT l.loja_id, l.tipo, l.vencimento, s.quitado, count(*)::int qtd,
                   (count(*) FILTER (WHERE greatest(l.valor + l.juros - l.desconto - l.valor_pago, 0) > 0))::int qtd_com_saldo,
                   sum(l.valor + l.juros - l.desconto) total, sum(l.valor_pago) pago, sum(greatest(l.valor + l.juros - l.desconto - l.valor_pago, 0)) saldo
              FROM lancamentos l JOIN situacoes_financeiro s ON s.id = l.situacao_id
             WHERE l.tenant_id = p_tenant AND l.deleted_at IS NULL AND l.cancelado_em IS NULL GROUP BY 1, 2, 3, 4) e
      FULL JOIN (SELECT * FROM resumo_financeiro_dia WHERE tenant_id = p_tenant AND (qtd <> 0 OR qtd_com_saldo <> 0 OR total <> 0 OR pago <> 0 OR saldo <> 0)) a
        ON a.loja_id = e.loja_id AND a.tipo = e.tipo AND a.vencimento = e.vencimento AND a.quitado = e.quitado
     WHERE (e.qtd, e.qtd_com_saldo, e.total, e.pago, e.saldo) IS DISTINCT FROM (a.qtd, a.qtd_com_saldo, a.total, a.pago, a.saldo);
  -- movimento e última baixa por conta
  RETURN QUERY
    SELECT 'saldo_conta'::text, coalesce(e.conta_id, a.conta_id)::text,
           concat_ws('|', coalesce(e.movimento, 0), e.ultima_baixa), concat_ws('|', coalesce(a.movimento, 0), a.ultima_baixa)
      FROM (SELECT b.conta_id,
                   coalesce(sum(resumo_efeito_baixa(l.tipo, b.valor, b.juros, b.multa, b.desconto, b.tarifa, b.sem_caixa)) FILTER (WHERE l.deleted_at IS NULL AND l.cancelado_em IS NULL), 0) movimento,
                   max(b.created_at) ultima_baixa
              FROM lancamento_baixas b JOIN lancamentos l ON l.id = b.lancamento_id
             WHERE b.tenant_id = p_tenant AND b.conta_id IS NOT NULL AND b.estornada_em IS NULL GROUP BY 1) e
      FULL JOIN (SELECT * FROM saldo_conta WHERE tenant_id = p_tenant) a ON a.conta_id = e.conta_id
     WHERE (coalesce(e.movimento, 0), e.ultima_baixa) IS DISTINCT FROM (coalesce(a.movimento, 0), a.ultima_baixa);
END $$;

-- A empresa lê os resumos? Roda como quem chama (sob RLS: vê só a linha da própria empresa); sem linha, falso.
CREATE FUNCTION resumo_ativo() RETURNS boolean
LANGUAGE sql STABLE AS $$
  SELECT coalesce((SELECT e.ativo FROM resumo_estado e WHERE e.tenant_id = app_tenant()), false)
$$;

-- Liga a leitura pelos resumos. Recusa se algum resumo divergir da soma direta: reconstrua (resumo_reconstruir) e confira antes.
CREATE FUNCTION resumo_ativar(p_tenant uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  IF EXISTS (SELECT 1 FROM resumo_divergencias(p_tenant)) THEN
    RAISE EXCEPTION 'resumos da empresa % divergem da soma direta: reconstrua e confira antes de ativar', p_tenant;
  END IF;
  INSERT INTO resumo_estado AS e (tenant_id, ativo, verificado_em, ativado_em) VALUES (p_tenant, true, now(), now())
  ON CONFLICT (tenant_id) DO UPDATE SET ativo = true, verificado_em = now(), ativado_em = now(), atualizado_em = now();
END $$;

CREATE FUNCTION resumo_desativar(p_tenant uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  UPDATE resumo_estado SET ativo = false, atualizado_em = now() WHERE tenant_id = p_tenant;
END $$;
-- +goose StatementEnd

REVOKE EXECUTE ON FUNCTION resumo_reconstruir(uuid), resumo_divergencias(uuid), resumo_ativar(uuid), resumo_desativar(uuid) FROM PUBLIC;

-- +goose Down
SELECT 1;
