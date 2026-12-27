-- +goose Up
SET LOCAL lock_timeout = '10s';

-- ativo-59 (CT-10): linha da compra de bem do ativo imobilizado, irmã do uso e consumo (0186): serviço genérico, sem estoque. As
-- duas marcas não andam juntas. A restrição vai sem validar para não varrer a tabela: nas linhas de antes as duas são falsas.
ALTER TABLE compra_itens ADD COLUMN ativo_imobilizado boolean NOT NULL DEFAULT false;
ALTER TABLE compra_itens ADD CONSTRAINT compra_itens_uma_marca CHECK (NOT (uso_consumo AND ativo_imobilizado)) NOT VALID;

-- +goose Down
ALTER TABLE compra_itens DROP CONSTRAINT compra_itens_uma_marca;
ALTER TABLE compra_itens DROP COLUMN ativo_imobilizado;
