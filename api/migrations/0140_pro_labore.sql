-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app_seed_pro_labore(t uuid) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
  conta_mae uuid;
  ramo uuid;
  ordem_operacional int;
  codigo_mae text;
  categoria uuid;
  codigo_conta text;
  nome_categoria text := 'Pró-labore';
  sufixo int := 1;
BEGIN
  IF EXISTS (
    SELECT 1 FROM plano_contas WHERE tenant_id = t AND nivel = 3 AND movimentacao = 'pagamento'
      AND regexp_replace(lower(normalize(nome, NFD)), '[^a-z0-9]', '', 'g')
        IN ('prolabore', 'pagamentodeprolabore', 'remuneracaodossocios', 'remuneracaodesocios', 'remuneracaodossociosprolabore')
  ) THEN
    RETURN;
  END IF;

  SELECT id, codigo INTO conta_mae, codigo_mae
  FROM plano_contas WHERE tenant_id = t AND nivel = 2 AND movimentacao = 'pagamento' AND ativo
    AND regexp_replace(lower(normalize(nome, NFD)), '[^a-z0-9]', '', 'g') = 'despesascompessoal'
  ORDER BY codigo, id LIMIT 1;

  IF conta_mae IS NULL THEN
    SELECT id INTO ramo FROM plano_contas WHERE tenant_id = t AND codigo = '1' AND nivel = 1;
    IF ramo IS NULL THEN
      RETURN;
    END IF;
    SELECT '1.' || (coalesce(max(split_part(codigo, '.', 2)::int), 0) + 1) INTO codigo_mae
    FROM plano_contas WHERE tenant_id = t AND codigo ~ '^1[.][0-9]+$';
    INSERT INTO plano_contas (id, tenant_id, parent_id, codigo, nome, nivel, movimentacao)
    VALUES (gen_random_uuid(), t, ramo, codigo_mae, 'Despesas com pessoal', 2, 'pagamento')
    RETURNING id INTO conta_mae;
  END IF;

  SELECT coalesce(max(ordem), 600) INTO ordem_operacional FROM categorias_dre
  WHERE tenant_id = t AND parent_id IS NULL AND tipo = 'totalizador' AND ativo
    AND lower(nome) IN ('lucro operacional','resultado operacional');

  SELECT c.id INTO categoria FROM categorias_dre c
  LEFT JOIN categorias_dre g ON g.id = c.parent_id AND g.tenant_id = t
  WHERE c.tenant_id = t AND c.tipo = 'despesa' AND c.ativo AND (c.parent_id IS NULL OR g.ativo)
    AND regexp_replace(lower(normalize(c.nome, NFD)), '[^a-z0-9]', '', 'g') IN ('prolabore','prolaboredossocios')
  ORDER BY (c.parent_id IS NULL) DESC, c.ordem, c.id
  LIMIT 1;

  IF categoria IS NULL THEN
    WHILE EXISTS (
      SELECT 1 FROM categorias_dre
      WHERE tenant_id = t AND parent_id IS NULL AND lower(nome) = lower(nome_categoria)
    ) LOOP
      sufixo := sufixo + 1;
      nome_categoria := 'Pró-labore (' || sufixo || ')';
    END LOOP;
    INSERT INTO categorias_dre (id, tenant_id, nome, tipo, ordem)
    VALUES (gen_random_uuid(), t, nome_categoria, 'despesa', ordem_operacional + 1)
    RETURNING id INTO categoria;
    INSERT INTO categorias_dre (id, tenant_id, nome, tipo, ordem)
    VALUES (gen_random_uuid(), t, 'Resultado depois do pró-labore', 'totalizador', ordem_operacional + 2)
    ON CONFLICT DO NOTHING;
  END IF;

  SELECT codigo_mae || '.' || (coalesce(max(split_part(codigo, '.', 3)::int), 0) + 1) INTO codigo_conta
  FROM plano_contas WHERE tenant_id = t AND parent_id = conta_mae;

  INSERT INTO plano_contas (id, tenant_id, parent_id, codigo, nome, nivel, movimentacao, categoria_dre_id)
  VALUES (gen_random_uuid(), t, conta_mae, codigo_conta, 'Pró-labore', 3, 'pagamento', categoria);
END $$;
-- +goose StatementEnd

SELECT app_seed_pro_labore(id) FROM tenants;

-- +goose Down
-- A conta e a categoria podem já ter lançamentos. No rollback, ficam disponíveis como cadastros da empresa.
DROP FUNCTION app_seed_pro_labore(uuid);
