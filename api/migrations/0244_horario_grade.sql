-- YT-11: horários de acesso do funcionário em grade de meia hora (7 dias × 48 faixas), pintada na tela.
-- A grade é uma cadeia de 336 caracteres '0'/'1' (posição = dia*48 + faixa; dia 0 = domingo, faixa 0 = 00:00 às 00:29).
-- As colunas antigas (entrada, almoço, saída, dias) ficam como resumo para quem ainda usa o formato antigo.
-- A conversão do formato antigo para a grade marca a faixa só se ela cabe inteira na janela (entrada <= início da faixa e
-- fim da faixa <= saída) e não encosta no almoço; horários com minutos fora da meia hora arredondam para dentro (nunca abrem mais).
-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app_grade_legado(p_entrada time, p_ini time, p_fim time, p_saida time, p_dias smallint) RETURNS text
LANGUAGE sql IMMUTABLE AS $$
  SELECT string_agg(
    CASE WHEN (p_dias & (1 << d)) <> 0
      AND f * 30 >= extract(hour FROM p_entrada)::int * 60 + extract(minute FROM p_entrada)::int
      AND f * 30 + 29 <= extract(hour FROM p_saida)::int * 60 + extract(minute FROM p_saida)::int
      AND NOT (p_ini < p_fim
        AND f * 30 < extract(hour FROM p_fim)::int * 60 + extract(minute FROM p_fim)::int
        AND f * 30 + 29 >= extract(hour FROM p_ini)::int * 60 + extract(minute FROM p_ini)::int)
    THEN '1' ELSE '0' END, '' ORDER BY d, f)
  FROM generate_series(0, 6) d, generate_series(0, 47) f
$$;
-- +goose StatementEnd

ALTER TABLE funcionarios
  ADD COLUMN horario_grade text,
  ADD COLUMN encerrar_fora_horario boolean NOT NULL DEFAULT false;
UPDATE funcionarios SET horario_grade = app_grade_legado(hora_entrada, inicio_almoco, fim_almoco, hora_saida, dias_permitidos);
ALTER TABLE funcionarios
  ALTER COLUMN horario_grade SET NOT NULL,
  ALTER COLUMN horario_grade SET DEFAULT repeat('1', 336),
  ADD CONSTRAINT funcionarios_horario_grade_ck CHECK (length(horario_grade) = 336 AND horario_grade !~ '[^01]');

GRANT SELECT (horario_grade, encerrar_fora_horario) ON funcionarios TO nitrous_sys;

-- +goose Down
REVOKE SELECT (horario_grade, encerrar_fora_horario) ON funcionarios FROM nitrous_sys;
ALTER TABLE funcionarios DROP CONSTRAINT funcionarios_horario_grade_ck, DROP COLUMN horario_grade, DROP COLUMN encerrar_fora_horario;
DROP FUNCTION app_grade_legado(time, time, time, time, smallint);
