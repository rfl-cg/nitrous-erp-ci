-- +goose Up
-- Chaves estrangeiras não passam pelo RLS. Para que nenhuma linha aponte para um registro de outra empresa,
-- toda FK entre tabelas com tenant_id ganha uma FK composta (tenant_id, coluna) → (tenant_id, id).
-- A FK original continua cuidando do ON DELETE; a composta só garante que os dois lados são da mesma empresa.
-- Novas tabelas: rode de novo o bloco abaixo numa migration (ele é idempotente).

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_fk_tenant() RETURNS void LANGUAGE plpgsql AS $$
DECLARE
  r record;
  uq text;
  fk text;
BEGIN
  FOR r IN
    SELECT c.conrelid::regclass AS tabela, c.confrelid::regclass AS ref, a.attname AS coluna,
           c.conrelid AS tabela_oid, c.confrelid AS ref_oid
    FROM pg_constraint c
    JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
    WHERE c.contype = 'f' AND array_length(c.conkey, 1) = 1 AND a.attname <> 'tenant_id'
      AND c.connamespace = 'public'::regnamespace
      AND EXISTS (SELECT 1 FROM pg_attribute x WHERE x.attrelid = c.conrelid AND x.attname = 'tenant_id' AND NOT x.attisdropped)
      AND EXISTS (SELECT 1 FROM pg_attribute x WHERE x.attrelid = c.confrelid AND x.attname = 'tenant_id' AND NOT x.attisdropped)
  LOOP
    uq := left(replace(r.ref::text, '"', '') || '_tenant_id_uq', 63);
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid = r.ref_oid AND conname = uq) THEN
      EXECUTE format('ALTER TABLE %s ADD CONSTRAINT %I UNIQUE (tenant_id, id)', r.ref, uq);
    END IF;
    fk := left(replace(r.tabela::text, '"', '') || '_' || r.coluna || '_tenant_fk', 63);
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid = r.tabela_oid AND conname = fk) THEN
      EXECUTE format('ALTER TABLE %s ADD CONSTRAINT %I FOREIGN KEY (tenant_id, %I) REFERENCES %s (tenant_id, id)', r.tabela, fk, r.coluna, r.ref);
    END IF;
  END LOOP;
END $$;
-- +goose StatementEnd

SELECT app_fk_tenant();

-- +goose Down
SELECT 1;
