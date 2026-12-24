-- CAD-02 (revisão): anonimização parcial enquanto a guarda fiscal de 5 anos não acabou. O cadastro fica só com o mínimo que a nota
-- exige (nome e documento) e a data em que a anonimização completa passa a ser possível.
-- +goose Up
ALTER TABLE pessoas ADD COLUMN anonimizacao_completa_em date;
ALTER TABLE titular_solicitacoes ADD COLUMN completa_em date;
ALTER TABLE titular_solicitacoes DROP CONSTRAINT titular_solicitacoes_resultado_check;
ALTER TABLE titular_solicitacoes ADD CONSTRAINT titular_solicitacoes_resultado_check
  CHECK (resultado IN ('relatorio_gerado', 'anonimizado', 'anonimizado_parcial', 'recusado_bloqueado'));

-- +goose Down
ALTER TABLE titular_solicitacoes DROP CONSTRAINT titular_solicitacoes_resultado_check;
ALTER TABLE titular_solicitacoes ADD CONSTRAINT titular_solicitacoes_resultado_check CHECK (resultado IN ('relatorio_gerado', 'anonimizado', 'recusado_bloqueado'));
ALTER TABLE titular_solicitacoes DROP COLUMN completa_em;
ALTER TABLE pessoas DROP COLUMN anonimizacao_completa_em;
