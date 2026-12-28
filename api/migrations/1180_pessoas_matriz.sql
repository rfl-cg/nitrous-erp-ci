-- CRED-02: rede de clientes. A filial aponta para a matriz e as duas dividem o limite de crédito.
-- Sem tabela nova: a RLS (tenant_isolation) e o teste de isolamento de `pessoas` já cobrem a coluna.
-- Sem ciclo: a matriz não tem matriz (conferido no service) e ninguém é matriz de si mesmo (CHECK).

-- +goose Up
ALTER TABLE pessoas
  ADD COLUMN matriz_id uuid REFERENCES pessoas(id) ON DELETE SET NULL,
  ADD CONSTRAINT pessoas_matriz_propria CHECK (matriz_id IS NULL OR matriz_id <> id);
CREATE INDEX pessoas_matriz ON pessoas (tenant_id, matriz_id) WHERE matriz_id IS NOT NULL;
SELECT app_fk_tenant();

-- +goose Down
DROP INDEX pessoas_matriz;
ALTER TABLE pessoas DROP CONSTRAINT pessoas_matriz_propria;
ALTER TABLE pessoas DROP COLUMN matriz_id;
