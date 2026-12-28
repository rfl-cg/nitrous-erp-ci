-- LX-06b: o CNPJ lido da foto da fachada fica no rascunho da prospecção e pré-preenche o «Virar cliente» (sem validação de situação cadastral).
-- +goose Up
ALTER TABLE prospeccoes ADD COLUMN cnpj text NOT NULL DEFAULT '' CHECK (length(cnpj) <= 18);

-- +goose Down
ALTER TABLE prospeccoes DROP COLUMN cnpj;
