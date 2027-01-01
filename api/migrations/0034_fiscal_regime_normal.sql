-- +goose Up
ALTER FUNCTION app_seed_fiscal(uuid) RENAME TO app_seed_fiscal_simples;
-- +goose StatementBegin
CREATE FUNCTION app_seed_fiscal(t uuid) RETURNS void LANGUAGE plpgsql AS $$
DECLARE g record;
BEGIN
 PERFORM app_seed_fiscal_simples(t);
 FOR g IN SELECT * FROM (VALUES
 ('Venda regime normal BA - conferir contador','00','20.5'),
 ('Venda interestadual regime normal - conferir contador','00','12'),
 ('Venda ST regime normal - configurar NCM/MVA','10','20.5'),
 ('Revenda ST retida regime normal - conferir fornecedor','60','0')
 ) AS v(nome,cst,aliquota) LOOP
 IF NOT EXISTS (SELECT 1 FROM fiscal_grupos WHERE tenant_id=t AND nome=g.nome) THEN
 INSERT INTO fiscal_grupos(id,tenant_id,nome,regras) VALUES(gen_random_uuid(),t,g.nome,jsonb_build_array(jsonb_build_object(
 'ufs','[]'::jsonb,'icms',jsonb_build_object('situacao',g.cst,'origem',0,'aliquota',g.aliquota),
 'ipi',jsonb_build_object('situacao',''),
 'pis',jsonb_build_object('situacao','01','aliquota','1.65'),
 'cofins',jsonb_build_object('situacao','01','aliquota','7.6'),
 'ibscbs',jsonb_build_object('situacao','000','classificacao','000001'))));
 END IF;
 END LOOP;
END $$;
-- +goose StatementEnd
SELECT app_seed_fiscal(id) FROM tenants;
-- +goose Down
-- Preserva os grupos cadastrados e qualquer edição posterior do contador.
DROP FUNCTION app_seed_fiscal(uuid);
ALTER FUNCTION app_seed_fiscal_simples(uuid) RENAME TO app_seed_fiscal;
