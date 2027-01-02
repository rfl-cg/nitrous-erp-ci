-- X-41: perfil do emissor por loja (NT 2026.007 v1.11). 'normal' (padrão) é o que sempre valeu: NF-e com IE e ICMS.
-- 'exclusivo_ibscbs' é o contribuinte exclusivo de IBS/CBS sem inscrição estadual: NF-e sem IE, sem ICMS, com IBSCBS,
-- autorizada na SVRS. Nenhuma loja atual usa; fica desligado até o Rafael pedir (PENDENCIAS.md).

-- +goose Up
ALTER TABLE fiscal_lojas ADD COLUMN perfil_emissor text NOT NULL DEFAULT 'normal' CHECK (perfil_emissor IN ('normal','exclusivo_ibscbs'));

-- +goose Down
ALTER TABLE fiscal_lojas DROP COLUMN perfil_emissor;
