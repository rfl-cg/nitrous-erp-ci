-- ### contadores de numeração (para a API continuar de onde a semeadura parou)
INSERT INTO contadores (tenant_id, entidade, valor)
SELECT '{{T}}', e, v FROM (
  SELECT 'orcamento:' || loja_id AS e, max(numero_orcamento) AS v FROM pedidos WHERE tenant_id = '{{T}}' GROUP BY loja_id
  UNION ALL SELECT 'venda:' || loja_id, max(numero_venda) FROM pedidos WHERE tenant_id = '{{T}}' GROUP BY loja_id
  UNION ALL SELECT 'lancamento:' || loja_id, max(numero) FROM lancamentos WHERE tenant_id = '{{T}}' GROUP BY loja_id
  UNION ALL SELECT papel, max(codigo) FROM pessoas WHERE tenant_id = '{{T}}' GROUP BY papel
  UNION ALL SELECT 'funcionario', max(codigo) FROM funcionarios WHERE tenant_id = '{{T}}') c WHERE v IS NOT NULL
ON CONFLICT (tenant_id, entidade) DO UPDATE SET valor = GREATEST(contadores.valor, EXCLUDED.valor);
