-- LX-09: os produtos vistos em cada concorrente (com a ligação opcional a um item do cadastro) e os preços gravados depois da conferência.
-- +goose Up
CREATE TABLE monitor_produtos (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  empresa_id uuid NOT NULL REFERENCES monitor_empresas(id),
  nome       text NOT NULL CHECK (btrim(nome) <> ''),
  nome_norm  text NOT NULL,
  item_id    uuid REFERENCES itens(id) ON DELETE SET NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, empresa_id, nome_norm)
);
CREATE INDEX monitor_produtos_item ON monitor_produtos (tenant_id, item_id) WHERE item_id IS NOT NULL;

CREATE TABLE monitor_precos (
  id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id           uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  envio_id            uuid NOT NULL REFERENCES monitor_envios(id) ON DELETE CASCADE,
  empresa_id          uuid NOT NULL REFERENCES monitor_empresas(id),
  produto_id          uuid NOT NULL REFERENCES monitor_produtos(id) ON DELETE CASCADE,
  -- preço da embalagem cheia, por unidade comparável (preço lido ÷ quantidade do combo), em centavos
  preco_centavos      bigint NOT NULL CHECK (preco_centavos > 0),
  preco_lido_centavos bigint NOT NULL CHECK (preco_lido_centavos > 0),
  qtd                 int NOT NULL DEFAULT 1 CHECK (qtd >= 1),
  unidade             text NOT NULL DEFAULT 'un',
  -- fora de "un", o preço só entra no ranking se a pessoa informou quantas unidades vêm na embalagem (qtd >= 2); senão é de kg, litro
  -- ou caixa fechada e não se compara com o nosso preço por unidade
  comparavel          boolean NOT NULL DEFAULT true,
  texto_lido          text NOT NULL DEFAULT '',
  origem              text NOT NULL CHECK (origem IN ('ia', 'manual')),
  observado_em        date NOT NULL,
  valido_ate          date,
  created_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX monitor_precos_produto ON monitor_precos (tenant_id, produto_id, observado_em DESC, created_at DESC);
CREATE INDEX monitor_precos_empresa ON monitor_precos (tenant_id, empresa_id, observado_em DESC);
CREATE INDEX monitor_precos_envio ON monitor_precos (envio_id);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['monitor_produtos', 'monitor_precos'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE monitor_precos;
DROP TABLE monitor_produtos;
