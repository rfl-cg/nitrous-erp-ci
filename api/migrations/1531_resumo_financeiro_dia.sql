-- D-10: resumo financeiro por (loja, tipo, vencimento, quitado) para o painel e o resumo geral do Financeiro.
-- Contribuição de um lançamento (não excluído e não cancelado): 1 título; total = valor + juros - desconto; pago = valor_pago;
-- saldo = greatest(total - pago, 0); «quitado» vem da situação (situacoes_financeiro.quitado), por isso há uma linha por valor dele.
-- Gatilhos de STATEMENT com tabelas de transição em lancamentos e situacoes_financeiro somam só a diferença (novo menos antigo)
-- na MESMA transação: baixa, estorno, cancelamento, edição, exclusão, mudança de situação. Todo caminho de escrita passa
-- por lancamentos (as baixas atualizam valor_pago e a situação ali), então o gatilho cobre todos, inclusive SysTx.
-- Exclusão física de lançamento não é usada pelo produto; se um dia for, rode a reconstrução (resumo_financeiro_reconstruir).
-- +goose Up
CREATE TABLE resumo_financeiro_dia (
  tenant_id     uuid NOT NULL REFERENCES tenants(id),
  loja_id       uuid NOT NULL,
  tipo          text NOT NULL,
  vencimento    date NOT NULL,
  quitado       boolean NOT NULL,
  qtd           integer NOT NULL DEFAULT 0,
  qtd_com_saldo integer NOT NULL DEFAULT 0,
  total         numeric NOT NULL DEFAULT 0,
  pago          numeric NOT NULL DEFAULT 0,
  saldo         numeric NOT NULL DEFAULT 0,
  PRIMARY KEY (tenant_id, loja_id, tipo, vencimento, quitado)
);
ALTER TABLE resumo_financeiro_dia ENABLE ROW LEVEL SECURITY;
ALTER TABLE resumo_financeiro_dia FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON resumo_financeiro_dia USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
SELECT app_fk_tenant();

-- +goose StatementBegin
CREATE FUNCTION resumo_financeiro_reconstruir(p_tenant uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  LOCK TABLE resumo_financeiro_dia IN SHARE ROW EXCLUSIVE MODE;
  DELETE FROM resumo_financeiro_dia WHERE tenant_id = p_tenant;
  INSERT INTO resumo_financeiro_dia (tenant_id, loja_id, tipo, vencimento, quitado, qtd, qtd_com_saldo, total, pago, saldo)
    SELECT l.tenant_id, l.loja_id, l.tipo, l.vencimento, s.quitado, count(*),
           count(*) FILTER (WHERE greatest(l.valor + l.juros - l.desconto - l.valor_pago, 0) > 0),
           sum(l.valor + l.juros - l.desconto), sum(l.valor_pago), sum(greatest(l.valor + l.juros - l.desconto - l.valor_pago, 0))
      FROM lancamentos l JOIN situacoes_financeiro s ON s.id = l.situacao_id
     WHERE l.tenant_id = p_tenant AND l.deleted_at IS NULL AND l.cancelado_em IS NULL
     GROUP BY 1, 2, 3, 4, 5;
END $$;

CREATE FUNCTION resumo_financeiro_tg_lanc_i() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  INSERT INTO resumo_financeiro_dia AS r (tenant_id, loja_id, tipo, vencimento, quitado, qtd, qtd_com_saldo, total, pago, saldo)
  SELECT n.tenant_id, n.loja_id, n.tipo, n.vencimento, s.quitado, count(*),
         count(*) FILTER (WHERE greatest(n.valor + n.juros - n.desconto - n.valor_pago, 0) > 0),
         sum(n.valor + n.juros - n.desconto), sum(n.valor_pago), sum(greatest(n.valor + n.juros - n.desconto - n.valor_pago, 0))
    FROM novas n JOIN situacoes_financeiro s ON s.id = n.situacao_id
   WHERE n.deleted_at IS NULL AND n.cancelado_em IS NULL
   GROUP BY 1, 2, 3, 4, 5 ORDER BY 1, 2, 3, 4, 5
  ON CONFLICT (tenant_id, loja_id, tipo, vencimento, quitado) DO UPDATE SET qtd = r.qtd + EXCLUDED.qtd, qtd_com_saldo = r.qtd_com_saldo + EXCLUDED.qtd_com_saldo,
    total = r.total + EXCLUDED.total, pago = r.pago + EXCLUDED.pago, saldo = r.saldo + EXCLUDED.saldo;
  RETURN NULL;
END $$;

CREATE FUNCTION resumo_financeiro_tg_lanc_u() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  INSERT INTO resumo_financeiro_dia AS r (tenant_id, loja_id, tipo, vencimento, quitado, qtd, qtd_com_saldo, total, pago, saldo)
  SELECT x.tenant_id, x.loja_id, x.tipo, x.vencimento, x.quitado, sum(x.q), sum(x.qs), sum(x.t), sum(x.p), sum(x.sd) FROM (
    SELECT n.tenant_id, n.loja_id, n.tipo, n.vencimento, s.quitado, 1 q,
           (CASE WHEN greatest(n.valor + n.juros - n.desconto - n.valor_pago, 0) > 0 THEN 1 ELSE 0 END) qs,
           n.valor + n.juros - n.desconto t, n.valor_pago p, greatest(n.valor + n.juros - n.desconto - n.valor_pago, 0) sd
      FROM novas n JOIN velhas o ON o.id = n.id JOIN situacoes_financeiro s ON s.id = n.situacao_id
     WHERE n.deleted_at IS NULL AND n.cancelado_em IS NULL
       AND (n.loja_id, n.tipo, n.vencimento, n.valor, n.juros, n.desconto, n.valor_pago, n.situacao_id, n.deleted_at IS NULL, n.cancelado_em IS NULL)
           IS DISTINCT FROM (o.loja_id, o.tipo, o.vencimento, o.valor, o.juros, o.desconto, o.valor_pago, o.situacao_id, o.deleted_at IS NULL, o.cancelado_em IS NULL)
    UNION ALL
    SELECT o.tenant_id, o.loja_id, o.tipo, o.vencimento, s.quitado, -1,
           -(CASE WHEN greatest(o.valor + o.juros - o.desconto - o.valor_pago, 0) > 0 THEN 1 ELSE 0 END),
           -(o.valor + o.juros - o.desconto), -o.valor_pago, -greatest(o.valor + o.juros - o.desconto - o.valor_pago, 0)
      FROM novas n JOIN velhas o ON o.id = n.id JOIN situacoes_financeiro s ON s.id = o.situacao_id
     WHERE o.deleted_at IS NULL AND o.cancelado_em IS NULL
       AND (n.loja_id, n.tipo, n.vencimento, n.valor, n.juros, n.desconto, n.valor_pago, n.situacao_id, n.deleted_at IS NULL, n.cancelado_em IS NULL)
           IS DISTINCT FROM (o.loja_id, o.tipo, o.vencimento, o.valor, o.juros, o.desconto, o.valor_pago, o.situacao_id, o.deleted_at IS NULL, o.cancelado_em IS NULL)
  ) x GROUP BY 1, 2, 3, 4, 5
  HAVING sum(x.q) <> 0 OR sum(x.qs) <> 0 OR sum(x.t) <> 0 OR sum(x.p) <> 0 OR sum(x.sd) <> 0
  ORDER BY 1, 2, 3, 4, 5
  ON CONFLICT (tenant_id, loja_id, tipo, vencimento, quitado) DO UPDATE SET qtd = r.qtd + EXCLUDED.qtd, qtd_com_saldo = r.qtd_com_saldo + EXCLUDED.qtd_com_saldo,
    total = r.total + EXCLUDED.total, pago = r.pago + EXCLUDED.pago, saldo = r.saldo + EXCLUDED.saldo;
  RETURN NULL;
END $$;

CREATE FUNCTION resumo_financeiro_tg_lanc_d() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  INSERT INTO resumo_financeiro_dia AS r (tenant_id, loja_id, tipo, vencimento, quitado, qtd, qtd_com_saldo, total, pago, saldo)
  SELECT o.tenant_id, o.loja_id, o.tipo, o.vencimento, s.quitado, -count(*),
         -count(*) FILTER (WHERE greatest(o.valor + o.juros - o.desconto - o.valor_pago, 0) > 0),
         -sum(o.valor + o.juros - o.desconto), -sum(o.valor_pago), -sum(greatest(o.valor + o.juros - o.desconto - o.valor_pago, 0))
    FROM velhas o JOIN situacoes_financeiro s ON s.id = o.situacao_id
   WHERE o.deleted_at IS NULL AND o.cancelado_em IS NULL
   GROUP BY 1, 2, 3, 4, 5 ORDER BY 1, 2, 3, 4, 5
  ON CONFLICT (tenant_id, loja_id, tipo, vencimento, quitado) DO UPDATE SET qtd = r.qtd + EXCLUDED.qtd, qtd_com_saldo = r.qtd_com_saldo + EXCLUDED.qtd_com_saldo,
    total = r.total + EXCLUDED.total, pago = r.pago + EXCLUDED.pago, saldo = r.saldo + EXCLUDED.saldo;
  RETURN NULL;
END $$;

-- Mudou o «quitado» de uma situação: os lançamentos dela trocam de linha.
CREATE FUNCTION resumo_financeiro_tg_situacao_u() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  INSERT INTO resumo_financeiro_dia AS r (tenant_id, loja_id, tipo, vencimento, quitado, qtd, qtd_com_saldo, total, pago, saldo)
  SELECT x.tenant_id, x.loja_id, x.tipo, x.vencimento, x.quitado, sum(x.q), sum(x.qs), sum(x.t), sum(x.p), sum(x.sd) FROM (
    SELECT l.tenant_id, l.loja_id, l.tipo, l.vencimento, c.nq quitado, c.sinal q,
           c.sinal * (CASE WHEN greatest(l.valor + l.juros - l.desconto - l.valor_pago, 0) > 0 THEN 1 ELSE 0 END) qs,
           c.sinal * (l.valor + l.juros - l.desconto) t, c.sinal * l.valor_pago p, c.sinal * greatest(l.valor + l.juros - l.desconto - l.valor_pago, 0) sd
      FROM (SELECT n.id, n.quitado nq, o.quitado oq FROM novas n JOIN velhas o ON o.id = n.id WHERE n.quitado IS DISTINCT FROM o.quitado) m
      CROSS JOIN LATERAL (VALUES (m.nq, 1), (m.oq, -1)) c(nq, sinal)
      JOIN lancamentos l ON l.situacao_id = m.id AND l.deleted_at IS NULL AND l.cancelado_em IS NULL
  ) x GROUP BY 1, 2, 3, 4, 5
  HAVING sum(x.q) <> 0 OR sum(x.qs) <> 0 OR sum(x.t) <> 0 OR sum(x.p) <> 0 OR sum(x.sd) <> 0
  ORDER BY 1, 2, 3, 4, 5
  ON CONFLICT (tenant_id, loja_id, tipo, vencimento, quitado) DO UPDATE SET qtd = r.qtd + EXCLUDED.qtd, qtd_com_saldo = r.qtd_com_saldo + EXCLUDED.qtd_com_saldo,
    total = r.total + EXCLUDED.total, pago = r.pago + EXCLUDED.pago, saldo = r.saldo + EXCLUDED.saldo;
  RETURN NULL;
END $$;
-- +goose StatementEnd

CREATE TRIGGER resumo_financeiro_lanc_i AFTER INSERT ON lancamentos REFERENCING NEW TABLE AS novas FOR EACH STATEMENT EXECUTE FUNCTION resumo_financeiro_tg_lanc_i();
CREATE TRIGGER resumo_financeiro_lanc_u AFTER UPDATE ON lancamentos REFERENCING OLD TABLE AS velhas NEW TABLE AS novas FOR EACH STATEMENT EXECUTE FUNCTION resumo_financeiro_tg_lanc_u();
CREATE TRIGGER resumo_financeiro_lanc_d AFTER DELETE ON lancamentos REFERENCING OLD TABLE AS velhas FOR EACH STATEMENT EXECUTE FUNCTION resumo_financeiro_tg_lanc_d();
CREATE TRIGGER resumo_financeiro_situacao_u AFTER UPDATE ON situacoes_financeiro REFERENCING OLD TABLE AS velhas NEW TABLE AS novas FOR EACH STATEMENT EXECUTE FUNCTION resumo_financeiro_tg_situacao_u();

REVOKE EXECUTE ON FUNCTION resumo_financeiro_reconstruir(uuid) FROM PUBLIC;

-- Sem preenchimento aqui (ver a 1530): o comando `resumos ativar|reconstruir` preenche e confere antes de ligar a leitura.

-- +goose Down
SELECT 1;
