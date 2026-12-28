-- +goose Up
ALTER TABLE nota_eventos ADD COLUMN substituta_id uuid REFERENCES notas_fiscais(id);

-- Recupera a referência dos eventos registrados antes de existir a coluna.
-- Em caso de reutilização histórica, o primeiro registro reserva a substituta.
WITH referencias AS (
  SELECT DISTINCT ON (s.id) e.id AS evento_id, s.id AS substituta_id
  FROM nota_eventos e
  JOIN notas_fiscais o ON o.id = e.nota_id
  JOIN audit_log a ON a.tenant_id = e.tenant_id AND a.entidade_id = e.nota_id
    AND a.entidade = 'nota_fiscal' AND a.acao = 'cancelada'
    AND a.dados->>'protocolo' = e.protocolo
  JOIN notas_fiscais s ON s.tenant_id = e.tenant_id AND s.loja_id = o.loja_id
    AND s.ambiente = o.ambiente AND s.chave = a.dados->>'chave_substituta'
  WHERE e.tipo = 'cancelamento_substituicao' AND e.status = 'registrado'
  ORDER BY s.id, e.created_at, e.id
)
UPDATE nota_eventos e SET substituta_id = r.substituta_id
FROM referencias r WHERE e.id = r.evento_id;

CREATE UNIQUE INDEX nota_eventos_substituta_registrada
  ON nota_eventos (substituta_id)
  WHERE tipo = 'cancelamento_substituicao' AND status = 'registrado';
CREATE INDEX notas_fiscais_contingencia_substituta_idx ON notas_fiscais (contingencia_substituta_id)
  WHERE contingencia_substituta_id IS NOT NULL;

SELECT app_fk_tenant();

-- +goose Down
DROP INDEX notas_fiscais_contingencia_substituta_idx;
ALTER TABLE nota_eventos DROP COLUMN substituta_id;
