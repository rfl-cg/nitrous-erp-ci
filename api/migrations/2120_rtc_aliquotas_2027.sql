-- +goose Up
-- V27-02: alíquotas oficiais do IBS e da CBS para a nota datada de 2027 em diante, na mesma tabela das de 2026 (0120).
--   CBS 2027: 10,4% = 10,5% de referência (Resolução do Senado Federal nº 61, de 10/12/2026, art. 1º) menos 0,1 ponto (LC 214/2025,
--             art. 347). A CBS de 2028 ainda não foi publicada: fica sem linha e a regra do grupo precisa informá-la.
--   IBS 2027 e 2028: 0,05% da UF e 0,05% do município (EC 132/2023, ADCT art. 127; LC 214/2025, art. 344).
-- Os ids começam em 1000 para não colidir com os importados da calculadora da Receita. A imagem anterior ignora as linhas novas (de
-- 2027 em diante ela exige as alíquotas na regra e não consulta a tabela).
SET LOCAL lock_timeout = '10s';
INSERT INTO rtc_aliquota_referencia (id, valor, inicio_vigencia, fim_vigencia, tributo_id) VALUES
  (1001, 10.4, '2027-01-01', '2027-12-31', 2),
  (1002, 0.05, '2027-01-01', '2028-12-31', 3),
  (1003, 0.05, '2027-01-01', '2028-12-31', 4)
ON CONFLICT (id) DO NOTHING;

-- +goose Down
DELETE FROM rtc_aliquota_referencia WHERE id IN (1001, 1002, 1003);
