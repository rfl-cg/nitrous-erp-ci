-- D-10: saldo materializado das contas bancárias. O saldo era saldo_inicial + a soma de todas as baixas da conta a cada leitura
-- (243 mil baixas: 9,5 s). Agora saldo_conta guarda o MOVIMENTO (soma dos efeitos das baixas) e a data da última baixa;
-- o saldo é saldo_inicial + movimento (saldo_inicial segue em contas_bancarias, então editá-lo não exige recálculo).
-- Efeito de uma baixa (igual a efeitoBaixaSQL em financeiro/contas.go): receber = valor + juros + multa - desconto - tarifa;
-- pagar = -(valor + juros + multa - desconto + tarifa); baixa «sem caixa» (abatimento de adiantamento FIN-10 e uso de crédito do
-- cliente OE-29b, coluna sem_caixa da 1250) não move dinheiro: efeito zero. Só conta baixa não estornada de lançamento não excluído e não cancelado.
-- Gatilhos de STATEMENT (tabelas de transição) em lancamento_baixas e lancamentos somam só a diferença, na mesma transação
-- (baixa, estorno, transferência = duas baixas, cancelamento e exclusão do lançamento, troca de conta ou de tipo).
-- Limite conhecido: duas transferências simultâneas em sentidos opostos entre as mesmas contas podem travar uma na outra
-- (o banco derruba uma por deadlock e a API devolve erro para tentar de novo); exclusão física de lançamento não existe no produto.
-- +goose Up
CREATE TABLE saldo_conta (
  conta_id      uuid PRIMARY KEY,
  tenant_id     uuid NOT NULL REFERENCES tenants(id),
  movimento     numeric NOT NULL DEFAULT 0,
  ultima_baixa  timestamptz,
  atualizado_em timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX saldo_conta_tenant_idx ON saldo_conta (tenant_id);
ALTER TABLE saldo_conta ENABLE ROW LEVEL SECURITY;
ALTER TABLE saldo_conta FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON saldo_conta USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
SELECT app_fk_tenant();

-- +goose StatementBegin
CREATE FUNCTION resumo_efeito_baixa(p_tipo text, p_valor numeric, p_juros numeric, p_multa numeric, p_desconto numeric, p_tarifa numeric, p_sem_caixa boolean) RETURNS numeric
LANGUAGE sql IMMUTABLE AS $$
  SELECT CASE WHEN p_sem_caixa THEN 0 ELSE CASE p_tipo WHEN 'receber' THEN p_valor + p_juros + p_multa - p_desconto - p_tarifa ELSE -(p_valor + p_juros + p_multa - p_desconto + p_tarifa) END END
$$;

CREATE FUNCTION saldo_conta_reconstruir(p_tenant uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  LOCK TABLE saldo_conta IN SHARE ROW EXCLUSIVE MODE;
  DELETE FROM saldo_conta WHERE tenant_id = p_tenant;
  INSERT INTO saldo_conta (tenant_id, conta_id, movimento, ultima_baixa)
    SELECT b.tenant_id, b.conta_id,
           coalesce(sum(resumo_efeito_baixa(l.tipo, b.valor, b.juros, b.multa, b.desconto, b.tarifa, b.sem_caixa))
                    FILTER (WHERE l.deleted_at IS NULL AND l.cancelado_em IS NULL), 0),
           max(b.created_at)
      FROM lancamento_baixas b JOIN lancamentos l ON l.id = b.lancamento_id
     WHERE b.tenant_id = p_tenant AND b.conta_id IS NOT NULL AND b.estornada_em IS NULL
     GROUP BY 1, 2;
END $$;

CREATE FUNCTION saldo_conta_tg_baixas_i() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  INSERT INTO saldo_conta AS s (tenant_id, conta_id, movimento, ultima_baixa)
  SELECT b.tenant_id, b.conta_id,
         coalesce(sum(resumo_efeito_baixa(l.tipo, b.valor, b.juros, b.multa, b.desconto, b.tarifa, b.sem_caixa))
                  FILTER (WHERE l.deleted_at IS NULL AND l.cancelado_em IS NULL), 0),
         max(b.created_at)
    FROM novas b JOIN lancamentos l ON l.id = b.lancamento_id
   WHERE b.conta_id IS NOT NULL AND b.estornada_em IS NULL
   GROUP BY 1, 2 ORDER BY 2
  ON CONFLICT (conta_id) DO UPDATE SET movimento = s.movimento + EXCLUDED.movimento,
    ultima_baixa = greatest(s.ultima_baixa, EXCLUDED.ultima_baixa), atualizado_em = now();
  RETURN NULL;
END $$;

CREATE FUNCTION saldo_conta_tg_baixas_u() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  INSERT INTO saldo_conta AS s (tenant_id, conta_id, movimento)
  SELECT x.tenant_id, x.conta_id, sum(x.ef) FROM (
    SELECT n.tenant_id, n.conta_id, resumo_efeito_baixa(l.tipo, n.valor, n.juros, n.multa, n.desconto, n.tarifa, n.sem_caixa) ef
      FROM novas n JOIN velhas o ON o.id = n.id JOIN lancamentos l ON l.id = n.lancamento_id
     WHERE n.conta_id IS NOT NULL AND n.estornada_em IS NULL AND l.deleted_at IS NULL AND l.cancelado_em IS NULL
       AND (n.conta_id, n.valor, n.juros, n.multa, n.desconto, n.tarifa, n.sem_caixa, n.estornada_em IS NULL) IS DISTINCT FROM (o.conta_id, o.valor, o.juros, o.multa, o.desconto, o.tarifa, o.sem_caixa, o.estornada_em IS NULL)
    UNION ALL
    SELECT o.tenant_id, o.conta_id, -resumo_efeito_baixa(l.tipo, o.valor, o.juros, o.multa, o.desconto, o.tarifa, o.sem_caixa)
      FROM novas n JOIN velhas o ON o.id = n.id JOIN lancamentos l ON l.id = o.lancamento_id
     WHERE o.conta_id IS NOT NULL AND o.estornada_em IS NULL AND l.deleted_at IS NULL AND l.cancelado_em IS NULL
       AND (n.conta_id, n.valor, n.juros, n.multa, n.desconto, n.tarifa, n.sem_caixa, n.estornada_em IS NULL) IS DISTINCT FROM (o.conta_id, o.valor, o.juros, o.multa, o.desconto, o.tarifa, o.sem_caixa, o.estornada_em IS NULL)
  ) x GROUP BY 1, 2 HAVING sum(x.ef) <> 0 ORDER BY 2
  ON CONFLICT (conta_id) DO UPDATE SET movimento = s.movimento + EXCLUDED.movimento, atualizado_em = now();
  -- a última baixa só volta a ser calculada quando uma baixa que pode ser a mais recente saiu ou entrou da conta
  UPDATE saldo_conta s SET ultima_baixa = (SELECT max(b.created_at) FROM lancamento_baixas b WHERE b.conta_id = s.conta_id AND b.estornada_em IS NULL)
   WHERE s.conta_id IN (
     SELECT c.conta_id FROM (
       SELECT o.conta_id, o.created_at FROM novas n JOIN velhas o ON o.id = n.id
        WHERE o.conta_id IS NOT NULL AND (n.conta_id, n.estornada_em IS NULL) IS DISTINCT FROM (o.conta_id, o.estornada_em IS NULL)
       UNION ALL
       SELECT n.conta_id, n.created_at FROM novas n JOIN velhas o ON o.id = n.id
        WHERE n.conta_id IS NOT NULL AND (n.conta_id, n.estornada_em IS NULL) IS DISTINCT FROM (o.conta_id, o.estornada_em IS NULL)
     ) c GROUP BY c.conta_id HAVING max(c.created_at) >= coalesce((SELECT t.ultima_baixa FROM saldo_conta t WHERE t.conta_id = c.conta_id), '-infinity'));
  RETURN NULL;
END $$;

CREATE FUNCTION saldo_conta_tg_baixas_d() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  INSERT INTO saldo_conta AS s (tenant_id, conta_id, movimento)
  SELECT o.tenant_id, o.conta_id, -sum(resumo_efeito_baixa(l.tipo, o.valor, o.juros, o.multa, o.desconto, o.tarifa, o.sem_caixa))
    FROM velhas o JOIN lancamentos l ON l.id = o.lancamento_id
   WHERE o.conta_id IS NOT NULL AND o.estornada_em IS NULL AND l.deleted_at IS NULL AND l.cancelado_em IS NULL
   GROUP BY 1, 2 ORDER BY 2
  ON CONFLICT (conta_id) DO UPDATE SET movimento = s.movimento + EXCLUDED.movimento, atualizado_em = now();
  UPDATE saldo_conta s SET ultima_baixa = (SELECT max(b.created_at) FROM lancamento_baixas b WHERE b.conta_id = s.conta_id AND b.estornada_em IS NULL)
   WHERE s.conta_id IN (SELECT o.conta_id FROM velhas o WHERE o.conta_id IS NOT NULL AND o.estornada_em IS NULL);
  RETURN NULL;
END $$;

-- Lançamento cancelado, excluído (soft) ou de tipo trocado: suas baixas entram ou saem do saldo. Só os lançamentos que mudaram de
-- fato (CTE materializada) chegam às baixas, por LATERAL: o banco não varre as baixas da empresa a cada edição de lançamento.
CREATE FUNCTION saldo_conta_tg_lanc_u() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  INSERT INTO saldo_conta AS s (tenant_id, conta_id, movimento)
  WITH m AS MATERIALIZED (
    SELECT n.id, n.tenant_id, (n.deleted_at IS NULL AND n.cancelado_em IS NULL) nok, n.tipo ntipo, (o.deleted_at IS NULL AND o.cancelado_em IS NULL) ook, o.tipo otipo
      FROM novas n JOIN velhas o ON o.id = n.id
     WHERE (n.deleted_at IS NULL AND n.cancelado_em IS NULL, n.tipo) IS DISTINCT FROM (o.deleted_at IS NULL AND o.cancelado_em IS NULL, o.tipo))
  SELECT m.tenant_id, x.conta_id, sum(x.ef)
    FROM m CROSS JOIN LATERAL (
      SELECT b.conta_id,
             (CASE WHEN m.nok THEN resumo_efeito_baixa(m.ntipo, b.valor, b.juros, b.multa, b.desconto, b.tarifa, b.sem_caixa) ELSE 0 END)
           - (CASE WHEN m.ook THEN resumo_efeito_baixa(m.otipo, b.valor, b.juros, b.multa, b.desconto, b.tarifa, b.sem_caixa) ELSE 0 END) ef
        FROM lancamento_baixas b WHERE b.lancamento_id = m.id AND b.estornada_em IS NULL AND b.conta_id IS NOT NULL) x
   GROUP BY 1, 2 HAVING sum(x.ef) <> 0 ORDER BY 2
  ON CONFLICT (conta_id) DO UPDATE SET movimento = s.movimento + EXCLUDED.movimento, atualizado_em = now();
  RETURN NULL;
END $$;
-- +goose StatementEnd

CREATE TRIGGER saldo_conta_baixas_i AFTER INSERT ON lancamento_baixas REFERENCING NEW TABLE AS novas FOR EACH STATEMENT EXECUTE FUNCTION saldo_conta_tg_baixas_i();
CREATE TRIGGER saldo_conta_baixas_u AFTER UPDATE ON lancamento_baixas REFERENCING OLD TABLE AS velhas NEW TABLE AS novas FOR EACH STATEMENT EXECUTE FUNCTION saldo_conta_tg_baixas_u();
CREATE TRIGGER saldo_conta_baixas_d AFTER DELETE ON lancamento_baixas REFERENCING OLD TABLE AS velhas FOR EACH STATEMENT EXECUTE FUNCTION saldo_conta_tg_baixas_d();
CREATE TRIGGER saldo_conta_lanc_u AFTER UPDATE ON lancamentos REFERENCING OLD TABLE AS velhas NEW TABLE AS novas FOR EACH STATEMENT EXECUTE FUNCTION saldo_conta_tg_lanc_u();

REVOKE EXECUTE ON FUNCTION saldo_conta_reconstruir(uuid) FROM PUBLIC;

-- Sem preenchimento aqui (ver a 1530): o comando `resumos ativar|reconstruir` preenche e confere antes de ligar a leitura.

-- +goose Down
SELECT 1;
