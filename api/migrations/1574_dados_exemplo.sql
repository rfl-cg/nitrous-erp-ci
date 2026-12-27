-- DEMO-01: dados de exemplo em um clique. Cada linha marca um registro criado pela carga de exemplo (cliente, fornecedor, produto,
-- venda ou lançamento), para «Remover dados de exemplo» apagar só o que tem a marca. Os registros nascem pelos services de cada
-- módulo (nunca por SQL direto); esta tabela só guarda a marca.
--   chave     identidade estável do registro na carga («produto-01»): carregar de novo não duplica.
--   impressao md5 da linha do registro ao fim da carga: se mudou, a pessoa mexeu (editou, baixou, trocou o cliente) e a remoção
--             deixa o registro como está e solta a marca (ele passa a ser da pessoa).
-- Uma coluna por tipo de registro (exatamente uma preenchida), para ter chave estrangeira de verdade em vez de um id solto.

-- +goose Up
CREATE TABLE dados_exemplo (
  tenant_id      uuid NOT NULL REFERENCES tenants(id),
  chave          text NOT NULL CHECK (length(chave) BETWEEN 1 AND 60),
  entidade       text NOT NULL CHECK (entidade IN ('cliente','fornecedor','produto','venda','lancamento')),
  pessoa_id      uuid REFERENCES pessoas(id) ON DELETE CASCADE,
  item_id        uuid REFERENCES itens(id) ON DELETE CASCADE,
  pedido_id      uuid REFERENCES pedidos(id) ON DELETE CASCADE,
  lancamento_id  uuid REFERENCES lancamentos(id) ON DELETE CASCADE,
  impressao      text NOT NULL DEFAULT '',
  criado_em      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, chave),
  CHECK ((pessoa_id IS NOT NULL)::int + (item_id IS NOT NULL)::int + (pedido_id IS NOT NULL)::int + (lancamento_id IS NOT NULL)::int = 1),
  CHECK ((entidade IN ('cliente','fornecedor')) = (pessoa_id IS NOT NULL)
     AND (entidade = 'produto') = (item_id IS NOT NULL)
     AND (entidade = 'venda') = (pedido_id IS NOT NULL)
     AND (entidade = 'lancamento') = (lancamento_id IS NOT NULL))
);
-- um registro tem uma marca só; os índices também servem às chaves estrangeiras (sem filtro além de IS NOT NULL)
CREATE UNIQUE INDEX dados_exemplo_pessoa_uq ON dados_exemplo (tenant_id, pessoa_id) WHERE pessoa_id IS NOT NULL;
CREATE UNIQUE INDEX dados_exemplo_item_uq ON dados_exemplo (tenant_id, item_id) WHERE item_id IS NOT NULL;
CREATE UNIQUE INDEX dados_exemplo_pedido_uq ON dados_exemplo (tenant_id, pedido_id) WHERE pedido_id IS NOT NULL;
CREATE UNIQUE INDEX dados_exemplo_lancamento_uq ON dados_exemplo (tenant_id, lancamento_id) WHERE lancamento_id IS NOT NULL;

-- +goose StatementBegin
DO $$
BEGIN
  ALTER TABLE dados_exemplo ENABLE ROW LEVEL SECURITY;
  ALTER TABLE dados_exemplo FORCE ROW LEVEL SECURITY;
  CREATE POLICY tenant_isolation ON dados_exemplo USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
END $$;
-- +goose StatementEnd

GRANT SELECT, INSERT, UPDATE, DELETE ON dados_exemplo TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE dados_exemplo;
