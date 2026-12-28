-- D-10: resumo de vendas por dia para o painel. O painel lia dezenas de milhares de pedidos a cada widget (42 a 57 s com
-- 200 mil pedidos); agora lê algumas centenas de linhas desta tabela.
--
-- Como fica certo: gatilhos de STATEMENT (com tabelas de transição) em pedidos, pedido_itens, pedido_parcelas e
-- situacoes_pedido chamam resumo_vendas_recalcular, na MESMA transação da escrita. Gatilho no banco (e não código nos
-- services) porque pedido é escrito por vários caminhos (vendas, orçamentos, devolução, nota, migração, SysTx); assim
-- nenhum caminho novo escapa. O recálculo compara o que o pedido contribui AGORA com o instantâneo guardado
-- (resumo_vendas_pedido) e soma só a diferença nas linhas do dia (INSERT ... ON CONFLICT DO UPDATE SET x = x + EXCLUDED.x:
-- duas escritas no mesmo dia nunca perdem soma). Bloqueios consultivos (1024 faixas por hash do pedido) serializam recálculos do mesmo pedido.
--
-- O que conta (idêntico ao relatório de vendas que o painel usava): pedido não excluído, etapa 'venda', situação com
-- lanca_financeiro, data_venda preenchida. Custo = soma de quantidade x custo_unit dos itens. Formas = rateio do total do
-- pedido pelas parcelas (pedido sem parcelas, ou com soma zero, vai para «Não informado»).
-- Chave sem valor (vendedor ou forma ausente) usa o uuid nulo 00000000-0000-0000-0000-000000000000.
-- Reconstrução por empresa: SELECT resumo_vendas_reconstruir('<tenant>'); (ver docs/PRODUCAO.md e api/cmd/resumos).
-- +goose Up
CREATE TABLE resumo_vendas_pedido (
  pedido_id   uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  loja_id     uuid NOT NULL,
  vendedor_id uuid NOT NULL,
  dia         date NOT NULL,
  total       numeric NOT NULL,
  custo       numeric NOT NULL,
  formas      jsonb NOT NULL DEFAULT '{}'
);
CREATE INDEX resumo_vendas_pedido_tenant_idx ON resumo_vendas_pedido (tenant_id);

CREATE TABLE resumo_vendas_dia (
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  loja_id     uuid NOT NULL,
  vendedor_id uuid NOT NULL,
  dia         date NOT NULL,
  qtd         integer NOT NULL DEFAULT 0,
  total       numeric NOT NULL DEFAULT 0,
  custo       numeric NOT NULL DEFAULT 0,
  PRIMARY KEY (tenant_id, loja_id, dia, vendedor_id)
);

CREATE TABLE resumo_vendas_dia_forma (
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  loja_id     uuid NOT NULL,
  vendedor_id uuid NOT NULL,
  dia         date NOT NULL,
  forma_id    uuid NOT NULL,
  valor       numeric NOT NULL DEFAULT 0,
  PRIMARY KEY (tenant_id, loja_id, dia, vendedor_id, forma_id)
);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['resumo_vendas_pedido', 'resumo_vendas_dia', 'resumo_vendas_dia_forma'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

SELECT app_fk_tenant();

-- Rateio do total do pedido pelas formas das parcelas (mesma conta do relatório de vendas): jsonb {forma_id: valor exato}.
-- +goose StatementBegin
CREATE FUNCTION resumo_vendas_formas(p_pedido uuid, p_total numeric) RETURNS jsonb
LANGUAGE sql STABLE AS $$
  SELECT coalesce(jsonb_object_agg(f.k, f.v), '{}'::jsonb) FROM (
    SELECT coalesce(pp.forma_id::text, '00000000-0000-0000-0000-000000000000') k, sum(p_total * pp.valor / ps.total) v
      FROM pedido_parcelas pp
      CROSS JOIN LATERAL (SELECT sum(x.valor) total FROM pedido_parcelas x WHERE x.pedido_id = p_pedido) ps
     WHERE pp.pedido_id = p_pedido AND ps.total <> 0
     GROUP BY 1
    UNION ALL
    SELECT '00000000-0000-0000-0000-000000000000', p_total
     WHERE NOT EXISTS (SELECT 1 FROM pedido_parcelas x WHERE x.pedido_id = p_pedido HAVING sum(x.valor) <> 0)
  ) f
$$;
-- +goose StatementEnd

-- O que cada pedido contribui hoje. p_ids nulo = todos; p_tenant nulo = todas as empresas.
-- +goose StatementBegin
CREATE FUNCTION resumo_vendas_calcular(p_ids uuid[], p_tenant uuid)
RETURNS TABLE (pedido_id uuid, tenant_id uuid, loja_id uuid, vendedor_id uuid, dia date, total numeric, custo numeric, formas jsonb)
LANGUAGE sql STABLE AS $$
  SELECT p.id, p.tenant_id, p.loja_id, coalesce(p.vendedor_id, '00000000-0000-0000-0000-000000000000'::uuid), p.data_venda, p.total::numeric,
         coalesce((SELECT sum(x.quantidade * x.custo_unit) FROM pedido_itens x WHERE x.pedido_id = p.id), 0),
         resumo_vendas_formas(p.id, p.total)
    FROM pedidos p JOIN situacoes_pedido s ON s.id = p.situacao_venda_id
   WHERE (p_ids IS NULL OR p.id = ANY(p_ids)) AND (p_tenant IS NULL OR p.tenant_id = p_tenant)
     AND p.deleted_at IS NULL AND p.etapa = 'venda' AND s.lanca_financeiro AND p.data_venda IS NOT NULL
$$;
-- +goose StatementEnd

-- Aplica a diferença entre o instantâneo e o que o pedido contribui agora.
-- +goose StatementBegin
CREATE FUNCTION resumo_vendas_recalcular(p_ids uuid[]) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  IF p_ids IS NULL OR cardinality(p_ids) = 0 THEN
    RETURN;
  END IF;
  -- Serializa recálculos do mesmo pedido. Em 1024 faixas (e não um bloqueio por pedido): uma troca em massa (milhares de pedidos
  -- numa instrução) não pode estourar a tabela de bloqueios (max_locks_per_transaction); as faixas vão em ordem para não travar.
  PERFORM pg_advisory_xact_lock(536, x.f) FROM (SELECT DISTINCT (hashtext(i::text) & 1023) f FROM unnest(p_ids) i ORDER BY 1) x;
  WITH novo AS (SELECT * FROM resumo_vendas_calcular(p_ids, NULL)),
  velho AS (SELECT * FROM resumo_vendas_pedido WHERE pedido_id = ANY(p_ids)),
  d_dia AS (
    SELECT x.tenant_id, x.loja_id, x.vendedor_id, x.dia, sum(x.q) q, sum(x.t) t, sum(x.c) c FROM (
      SELECT tenant_id, loja_id, vendedor_id, dia, 1 q, total t, custo c FROM novo
      UNION ALL SELECT tenant_id, loja_id, vendedor_id, dia, -1, -total, -custo FROM velho
    ) x GROUP BY 1, 2, 3, 4 HAVING sum(x.q) <> 0 OR sum(x.t) <> 0 OR sum(x.c) <> 0 ORDER BY 1, 2, 4, 3
  ),
  ins_dia AS (
    INSERT INTO resumo_vendas_dia AS r (tenant_id, loja_id, vendedor_id, dia, qtd, total, custo)
    SELECT tenant_id, loja_id, vendedor_id, dia, q, t, c FROM d_dia
    ON CONFLICT (tenant_id, loja_id, dia, vendedor_id) DO UPDATE SET qtd = r.qtd + EXCLUDED.qtd, total = r.total + EXCLUDED.total, custo = r.custo + EXCLUDED.custo
  ),
  d_forma AS (
    SELECT x.tenant_id, x.loja_id, x.vendedor_id, x.dia, x.forma_id, sum(x.v) v FROM (
      SELECT n.tenant_id, n.loja_id, n.vendedor_id, n.dia, f.key::uuid forma_id, f.value::numeric v FROM novo n, jsonb_each_text(n.formas) f
      UNION ALL SELECT o.tenant_id, o.loja_id, o.vendedor_id, o.dia, f.key::uuid, -f.value::numeric FROM velho o, jsonb_each_text(o.formas) f
    ) x GROUP BY 1, 2, 3, 4, 5 HAVING sum(x.v) <> 0 ORDER BY 1, 2, 4, 3, 5
  ),
  ins_forma AS (
    INSERT INTO resumo_vendas_dia_forma AS r (tenant_id, loja_id, vendedor_id, dia, forma_id, valor)
    SELECT tenant_id, loja_id, vendedor_id, dia, forma_id, v FROM d_forma
    ON CONFLICT (tenant_id, loja_id, dia, vendedor_id, forma_id) DO UPDATE SET valor = r.valor + EXCLUDED.valor
  ),
  del_snap AS (
    DELETE FROM resumo_vendas_pedido WHERE pedido_id = ANY(p_ids) AND pedido_id NOT IN (SELECT pedido_id FROM novo)
  )
  INSERT INTO resumo_vendas_pedido AS r (pedido_id, tenant_id, loja_id, vendedor_id, dia, total, custo, formas)
  SELECT n.pedido_id, n.tenant_id, n.loja_id, n.vendedor_id, n.dia, n.total, n.custo, n.formas FROM novo n
   WHERE NOT EXISTS (SELECT 1 FROM velho v WHERE v.pedido_id = n.pedido_id
     AND (v.loja_id, v.vendedor_id, v.dia, v.total, v.custo, v.formas) IS NOT DISTINCT FROM (n.loja_id, n.vendedor_id, n.dia, n.total, n.custo, n.formas))
  ON CONFLICT (pedido_id) DO UPDATE SET loja_id = EXCLUDED.loja_id, vendedor_id = EXCLUDED.vendedor_id, dia = EXCLUDED.dia,
    total = EXCLUDED.total, custo = EXCLUDED.custo, formas = EXCLUDED.formas;
END $$;
-- +goose StatementEnd

-- Reconstrução (do zero) de uma empresa. Trava as três tabelas por instantes para não cruzar com escritas em curso.
-- +goose StatementBegin
CREATE FUNCTION resumo_vendas_reconstruir(p_tenant uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  LOCK TABLE resumo_vendas_pedido, resumo_vendas_dia, resumo_vendas_dia_forma IN SHARE ROW EXCLUSIVE MODE;
  DELETE FROM resumo_vendas_dia_forma WHERE tenant_id = p_tenant;
  DELETE FROM resumo_vendas_dia WHERE tenant_id = p_tenant;
  DELETE FROM resumo_vendas_pedido WHERE tenant_id = p_tenant;
  INSERT INTO resumo_vendas_pedido (pedido_id, tenant_id, loja_id, vendedor_id, dia, total, custo, formas)
    SELECT pedido_id, tenant_id, loja_id, vendedor_id, dia, total, custo, formas FROM resumo_vendas_calcular(NULL, p_tenant);
  INSERT INTO resumo_vendas_dia (tenant_id, loja_id, vendedor_id, dia, qtd, total, custo)
    SELECT tenant_id, loja_id, vendedor_id, dia, count(*), sum(total), sum(custo) FROM resumo_vendas_pedido WHERE tenant_id = p_tenant GROUP BY 1, 2, 3, 4;
  INSERT INTO resumo_vendas_dia_forma (tenant_id, loja_id, vendedor_id, dia, forma_id, valor)
    SELECT n.tenant_id, n.loja_id, n.vendedor_id, n.dia, f.key::uuid, sum(f.value::numeric)
      FROM resumo_vendas_pedido n, jsonb_each_text(n.formas) f WHERE n.tenant_id = p_tenant GROUP BY 1, 2, 3, 4, 5 HAVING sum(f.value::numeric) <> 0;
END $$;
-- +goose StatementEnd

-- Gatilhos (um por evento: tabela de transição não vale para vários eventos).
-- +goose StatementBegin
CREATE FUNCTION resumo_vendas_tg_pedidos_i() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  PERFORM resumo_vendas_recalcular(ARRAY(SELECT id FROM novas WHERE etapa = 'venda' AND deleted_at IS NULL));
  RETURN NULL;
END $$;
CREATE FUNCTION resumo_vendas_tg_pedidos_u() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  PERFORM resumo_vendas_recalcular(ARRAY(
    SELECT n.id FROM novas n JOIN velhas o ON o.id = n.id
     WHERE (n.etapa = 'venda' OR o.etapa = 'venda')
       AND (n.etapa, n.deleted_at IS NULL, n.situacao_venda_id, n.loja_id, n.vendedor_id, n.data_venda, n.total)
           IS DISTINCT FROM (o.etapa, o.deleted_at IS NULL, o.situacao_venda_id, o.loja_id, o.vendedor_id, o.data_venda, o.total)));
  RETURN NULL;
END $$;
CREATE FUNCTION resumo_vendas_tg_pedidos_d() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  PERFORM resumo_vendas_recalcular(ARRAY(SELECT id FROM velhas WHERE etapa = 'venda'));
  RETURN NULL;
END $$;
CREATE FUNCTION resumo_vendas_tg_itens_i() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  PERFORM resumo_vendas_recalcular(ARRAY(SELECT DISTINCT n.pedido_id FROM novas n JOIN pedidos p ON p.id = n.pedido_id WHERE p.etapa = 'venda' AND p.deleted_at IS NULL));
  RETURN NULL;
END $$;
CREATE FUNCTION resumo_vendas_tg_itens_d() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  PERFORM resumo_vendas_recalcular(ARRAY(SELECT DISTINCT n.pedido_id FROM velhas n JOIN pedidos p ON p.id = n.pedido_id WHERE p.etapa = 'venda' AND p.deleted_at IS NULL));
  RETURN NULL;
END $$;
CREATE FUNCTION resumo_vendas_tg_parcelas_i() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  PERFORM resumo_vendas_recalcular(ARRAY(SELECT DISTINCT n.pedido_id FROM novas n JOIN pedidos p ON p.id = n.pedido_id WHERE p.etapa = 'venda' AND p.deleted_at IS NULL));
  RETURN NULL;
END $$;
CREATE FUNCTION resumo_vendas_tg_parcelas_d() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  PERFORM resumo_vendas_recalcular(ARRAY(SELECT DISTINCT n.pedido_id FROM velhas n JOIN pedidos p ON p.id = n.pedido_id WHERE p.etapa = 'venda' AND p.deleted_at IS NULL));
  RETURN NULL;
END $$;
CREATE FUNCTION resumo_vendas_tg_situacoes_u() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  PERFORM resumo_vendas_recalcular(ARRAY(
    SELECT p.id FROM pedidos p
     WHERE p.etapa = 'venda' AND p.deleted_at IS NULL
       AND p.situacao_venda_id IN (SELECT n.id FROM novas n JOIN velhas o ON o.id = n.id WHERE n.lanca_financeiro IS DISTINCT FROM o.lanca_financeiro)));
  RETURN NULL;
END $$;
-- +goose StatementEnd

CREATE TRIGGER resumo_vendas_pedidos_i AFTER INSERT ON pedidos REFERENCING NEW TABLE AS novas FOR EACH STATEMENT EXECUTE FUNCTION resumo_vendas_tg_pedidos_i();
CREATE TRIGGER resumo_vendas_pedidos_u AFTER UPDATE ON pedidos REFERENCING OLD TABLE AS velhas NEW TABLE AS novas FOR EACH STATEMENT EXECUTE FUNCTION resumo_vendas_tg_pedidos_u();
CREATE TRIGGER resumo_vendas_pedidos_d AFTER DELETE ON pedidos REFERENCING OLD TABLE AS velhas FOR EACH STATEMENT EXECUTE FUNCTION resumo_vendas_tg_pedidos_d();
CREATE TRIGGER resumo_vendas_itens_i AFTER INSERT ON pedido_itens REFERENCING NEW TABLE AS novas FOR EACH STATEMENT EXECUTE FUNCTION resumo_vendas_tg_itens_i();
CREATE TRIGGER resumo_vendas_itens_u AFTER UPDATE ON pedido_itens REFERENCING OLD TABLE AS velhas NEW TABLE AS novas FOR EACH STATEMENT EXECUTE FUNCTION resumo_vendas_tg_itens_i();
CREATE TRIGGER resumo_vendas_itens_d AFTER DELETE ON pedido_itens REFERENCING OLD TABLE AS velhas FOR EACH STATEMENT EXECUTE FUNCTION resumo_vendas_tg_itens_d();
CREATE TRIGGER resumo_vendas_parcelas_i AFTER INSERT ON pedido_parcelas REFERENCING NEW TABLE AS novas FOR EACH STATEMENT EXECUTE FUNCTION resumo_vendas_tg_parcelas_i();
CREATE TRIGGER resumo_vendas_parcelas_u AFTER UPDATE ON pedido_parcelas REFERENCING OLD TABLE AS velhas NEW TABLE AS novas FOR EACH STATEMENT EXECUTE FUNCTION resumo_vendas_tg_parcelas_i();
CREATE TRIGGER resumo_vendas_parcelas_d AFTER DELETE ON pedido_parcelas REFERENCING OLD TABLE AS velhas FOR EACH STATEMENT EXECUTE FUNCTION resumo_vendas_tg_parcelas_d();
CREATE TRIGGER resumo_vendas_situacoes_u AFTER UPDATE ON situacoes_pedido REFERENCING OLD TABLE AS velhas NEW TABLE AS novas FOR EACH STATEMENT EXECUTE FUNCTION resumo_vendas_tg_situacoes_u();

-- Só o dono do banco (migrations, comando de reconstrução) chama estas: com SECURITY DEFINER, uma chamada do app
-- poderia mexer ou ler outra empresa. Os gatilhos continuam funcionando (não exigem EXECUTE de quem escreve).
REVOKE EXECUTE ON FUNCTION resumo_vendas_recalcular(uuid[]), resumo_vendas_reconstruir(uuid) FROM PUBLIC;

-- Sem preenchimento aqui: a migration só cria as estruturas e os gatilhos (rápida e sem travar as escritas por minutos em produção).
-- O preenchimento do que já existe é do comando `resumos ativar|reconstruir` (docs/PRODUCAO.md §13.1); até lá a leitura fica desligada.

-- +goose Down
SELECT 1;
