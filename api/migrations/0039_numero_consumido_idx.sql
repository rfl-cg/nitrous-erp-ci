-- +goose Up
-- Número tomado por outra chave na SEFAZ (Conciliar › Desistir): a checagem roda em toda emissão e reserva de número.
-- Sem este índice parcial o planejador varre o audit_log inteiro (a maior tabela do sistema).
CREATE INDEX audit_log_numero_consumido_idx ON audit_log (tenant_id, (dados->>'loja_id'), (dados->>'numero'))
    WHERE entidade = 'nota_fiscal' AND acao = 'conciliada_desistida';
-- +goose Down
DROP INDEX audit_log_numero_consumido_idx;
