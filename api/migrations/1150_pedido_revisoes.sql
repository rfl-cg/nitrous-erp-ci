-- +goose Up
-- ORC-01: revisões do orçamento. «Nova revisão» guarda um retrato do orçamento (itens, preços, descontos, parcelas, validade,
-- observações) como revisão N e o pedido segue sendo o mesmo documento (mesmo número, mesmo link). A revisão é imutável:
-- restaurar uma revisão grava outra nova, nada é apagado.
CREATE TABLE pedido_revisoes (
  id         uuid PRIMARY KEY,
  tenant_id  uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  pedido_id  uuid NOT NULL REFERENCES pedidos(id) ON DELETE CASCADE,
  numero     int  NOT NULL CHECK (numero > 0),
  dados      jsonb NOT NULL,
  motivo     text NOT NULL DEFAULT '',
  criada_por uuid REFERENCES users(id),
  criada_em  timestamptz NOT NULL DEFAULT now()
);
-- numeração sequencial por pedido, sem buraco nem repetição
CREATE UNIQUE INDEX pedido_revisoes_numero ON pedido_revisoes (tenant_id, pedido_id, numero);
ALTER TABLE pedido_revisoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE pedido_revisoes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pedido_revisoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- imutável: sem UPDATE (a revisão é o retrato de um momento), e a aplicação nem pode apagar. O ON DELETE CASCADE do pedido
-- segue valendo (a checagem da FK roda com o dono da tabela, não com o nitrous_app).
-- +goose StatementBegin
CREATE FUNCTION pedido_revisoes_sem_update() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'pedido_revisoes é imutável: grave uma nova revisão';
END $$;
-- +goose StatementEnd
CREATE TRIGGER pedido_revisoes_imutavel BEFORE UPDATE ON pedido_revisoes FOR EACH ROW EXECUTE FUNCTION pedido_revisoes_sem_update();
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    REVOKE UPDATE, DELETE, TRUNCATE ON pedido_revisoes FROM nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE pedido_revisoes;
DROP FUNCTION pedido_revisoes_sem_update();
