-- ROB-136: no modo de numeração por CNPJ, a chave do contador passa a ser o CNPJ sem pontuação COM as letras do alfanumérico
-- ("<tipo>:cnpj:<documento>"); antes eram só os dígitos, e lojas de CNPJs diferentes com os mesmos dígitos dividiam a sequência.
-- Para que o próximo número não repita, esta migration COPIA o contador da chave antiga para a chave nova das lojas cujo CNPJ tem
-- letra. Nada é movido nem apagado, e contador nenhum recua (greatest): pode rodar de novo. CNPJ só com números tem a mesma chave
-- de antes e nenhuma linha dele é tocada.

-- +goose Up
INSERT INTO contadores (tenant_id, entidade, valor)
SELECT c.tenant_id, split_part(c.entidade, ':', 1) || ':cnpj:' || l.doc, max(c.valor)
  FROM (SELECT tenant_id,
               upper(regexp_replace(coalesce(cnpj, ''), '[^0-9A-Za-z]', '', 'g')) AS doc,
               regexp_replace(coalesce(cnpj, ''), '\D', '', 'g') AS digitos
          FROM lojas) l
  JOIN contadores c ON c.tenant_id = l.tenant_id
                   AND c.entidade = split_part(c.entidade, ':', 1) || ':cnpj:' || l.digitos
 WHERE l.doc ~ '[A-Z]'
 GROUP BY 1, 2
ON CONFLICT (tenant_id, entidade) DO UPDATE SET valor = greatest(contadores.valor, EXCLUDED.valor);

-- +goose Down
-- A cópia não é desfeita: a chave antiga continua como estava, e apagar a nova poderia repetir números já emitidos.
SELECT 1;
