-- CAD-04: cliente «em espera» (avisa) ou «bloqueado» (impede gerar venda), com motivo e data de liberação.
-- Todo cliente existente fica «liberado». Passada a data, a leitura trata como liberado (sem job).
-- Sem tabela nova: a RLS e o teste de isolamento de `pessoas` já cobrem.

-- +goose Up
ALTER TABLE pessoas
	ADD COLUMN venda_situacao text NOT NULL DEFAULT 'liberado' CHECK (venda_situacao IN ('liberado', 'em_espera', 'bloqueado')),
	ADD COLUMN venda_motivo text CHECK (venda_motivo IS NULL OR length(venda_motivo) <= 300),
	ADD COLUMN venda_libera_em date;

-- +goose Down
ALTER TABLE pessoas DROP COLUMN venda_libera_em, DROP COLUMN venda_motivo, DROP COLUMN venda_situacao;
