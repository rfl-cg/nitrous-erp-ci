-- X-58: a rotina diária que tira a redução de 20% (ME/EPP) das contas vencidas enxerga, entre empresas, só quais lojas e meses têm
-- antecipação com redução; o recálculo em si roda sob RLS, empresa por empresa.
-- +goose Up
GRANT SELECT (tenant_id, loja_id, competencia, devido, apurado, vencimento) ON antecipacoes_parciais TO nitrous_sys;
CREATE POLICY sys_vencida ON antecipacoes_parciais FOR SELECT TO nitrous_sys USING (devido <> apurado);

-- +goose Down
DROP POLICY sys_vencida ON antecipacoes_parciais;
REVOKE SELECT (tenant_id, loja_id, competencia, devido, apurado, vencimento) ON antecipacoes_parciais FROM nitrous_sys;
