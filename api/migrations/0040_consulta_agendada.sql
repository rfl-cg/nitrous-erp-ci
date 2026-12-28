-- +goose Up
-- X-05c: consulta agendada das notas de compras (DF-e Distribuição). Cada loja liga ou desliga a consulta automática e guarda o
-- resultado da última rodada (o NSU e o intervalo mínimo da SEFAZ continuam em distribuicao_estado).
ALTER TABLE fiscal_lojas ADD COLUMN consulta_automatica boolean NOT NULL DEFAULT true, ADD COLUMN consulta_auto_em timestamptz, ADD COLUMN consulta_auto_resultado text NOT NULL DEFAULT '';

-- A leitura entre empresas da consulta agendada passa por funções SECURITY DEFINER (padrão de app_link_documento, 0038): o papel
-- nitrous_sys não lê fiscal_lojas, fiscal_certificados nem lojas.cnpj; ele só recebe daqui o que a rodada precisa.
-- "Dona" de um (ambiente, CNPJ) é a loja ativa cujo A1 válido é desse CNPJ (com o emissor simulado, que não usa certificado, basta
-- a loja ter o CNPJ; nele nada vai à SEFAZ e CNPJs repetidos são comuns em teste, então a duplicidade não bloqueia). O CNPJ com mais de uma dona (mesmo dentro de uma empresa) não é consultado: ninguém sabe de quem é o cursor.
-- +goose StatementBegin
CREATE FUNCTION app_dfe_lojas_agendadas(p_simulado boolean, p_loja uuid) RETURNS TABLE (o_tenant uuid, o_loja uuid, o_cnpj text, o_ambiente int, o_proxima timestamptz, o_donas int)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  WITH donas AS (
    SELECT f.tenant_id AS tenant, f.loja_id AS loja, upper(regexp_replace(l.cnpj, '[^0-9A-Za-z]', '', 'g')) AS cnpj, f.nfe_ambiente::int AS ambiente,
           f.consulta_automatica AS ligada, f.consulta_auto_em AS em
    FROM fiscal_lojas f JOIN lojas l ON l.id = f.loja_id
    WHERE l.ativo AND coalesce(l.cnpj, '') <> ''
      AND (p_simulado OR EXISTS (SELECT 1 FROM fiscal_certificados c WHERE c.loja_id = f.loja_id AND c.valido_de <= now() AND c.valido_ate > now()
                                   AND c.documento <> '' AND left(upper(c.documento), 8) = left(upper(regexp_replace(l.cnpj, '[^0-9A-Za-z]', '', 'g')), 8)))
  )
  SELECT d.tenant, d.loja, d.cnpj, d.ambiente,
         -- O intervalo é do CNPJ na SEFAZ: vale a reserva gravada por QUALQUER loja nessa chave, mesmo que ela já tenha trocado
         -- de CNPJ ou de ambiente (senão a nova dona relê do NSU 0 dentro da hora).
         (SELECT max((e.distribuicao_estado->(d.ambiente::text || ':' || d.cnpj)->>'proxima_consulta')::timestamptz) FROM fiscal_lojas e
           WHERE e.distribuicao_estado ? (d.ambiente::text || ':' || d.cnpj)),
         CASE WHEN p_simulado THEN 1 ELSE (SELECT count(*)::int FROM donas x WHERE x.cnpj = d.cnpj AND x.ambiente = d.ambiente) END
  FROM donas d WHERE d.ligada AND (p_loja IS NULL OR d.loja = p_loja)
  ORDER BY coalesce(d.em, 'epoch'), d.loja
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION app_dfe_donas(p_ambiente int, p_cnpj text, p_loja uuid) RETURNS TABLE (o_outras int, o_propria boolean, o_proxima timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT d.outras, d.propria,
         -- A reserva vale pela chave (ambiente:CNPJ), qualquer que seja o CNPJ ou o ambiente atual da outra loja.
         (SELECT max((e.distribuicao_estado->(p_ambiente::text || ':' || upper(p_cnpj))->>'proxima_consulta')::timestamptz) FROM fiscal_lojas e
           WHERE e.loja_id <> p_loja AND p_cnpj <> '' AND e.distribuicao_estado ? (p_ambiente::text || ':' || upper(p_cnpj)))
  FROM (
    SELECT count(*) FILTER (WHERE f.loja_id <> p_loja AND l.ativo AND EXISTS (SELECT 1 FROM fiscal_certificados c WHERE c.loja_id = f.loja_id AND c.valido_de <= now() AND c.valido_ate > now() AND c.documento <> '' AND left(upper(c.documento), 8) = left(upper(p_cnpj), 8)))::int AS outras,
           coalesce(bool_or(f.loja_id = p_loja AND l.ativo AND EXISTS (SELECT 1 FROM fiscal_certificados c WHERE c.loja_id = f.loja_id AND c.valido_de <= now() AND c.valido_ate > now() AND c.documento <> '' AND left(upper(c.documento), 8) = left(upper(p_cnpj), 8))), false) AS propria
    FROM fiscal_lojas f JOIN lojas l ON l.id = f.loja_id
    WHERE f.nfe_ambiente = p_ambiente AND p_cnpj <> '' AND upper(regexp_replace(coalesce(l.cnpj, ''), '[^0-9A-Za-z]', '', 'g')) = upper(p_cnpj)
  ) d
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION app_dfe_lojas_agendadas(boolean, uuid), app_dfe_donas(int, text, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_dfe_lojas_agendadas(boolean, uuid), app_dfe_donas(int, text, uuid) TO nitrous_sys;

-- +goose Down
DROP FUNCTION app_dfe_donas(int, text, uuid);
DROP FUNCTION app_dfe_lojas_agendadas(boolean, uuid);
ALTER TABLE fiscal_lojas DROP COLUMN consulta_automatica, DROP COLUMN consulta_auto_em, DROP COLUMN consulta_auto_resultado;
