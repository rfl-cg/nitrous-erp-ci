-- +goose Up
-- COM-04: previsão de entrega da compra, «confirmado pelo fornecedor» e «Compras atrasadas». Tabela própria (uma linha por compra
-- com previsão) para não mexer em `compras`. A linha só existe enquanto houver uma previsão; apagar a previsão apaga a linha.
CREATE TABLE compra_acompanhamento (
  compra_id       uuid PRIMARY KEY REFERENCES compras(id) ON DELETE CASCADE,
  tenant_id       uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  prevista_em     date NOT NULL,
  confirmado_em   date,
  confirmado_por  text NOT NULL DEFAULT '',
  observacao      text NOT NULL DEFAULT '',
  updated_at      timestamptz NOT NULL DEFAULT now(),
  CHECK (confirmado_em IS NOT NULL OR confirmado_por = '')
);
CREATE INDEX compra_acompanhamento_prevista ON compra_acompanhamento (tenant_id, prevista_em);
ALTER TABLE compra_acompanhamento ENABLE ROW LEVEL SECURITY;
ALTER TABLE compra_acompanhamento FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON compra_acompanhamento USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- A compra «a receber»: de produto, aberta (situação visível, estoque ainda não lançado inteiro) e com saldo a chegar. É a mesma
-- conta da lista «a chegar» (estoque/recebimentos.go: aChegarWhere); a agenda, o sino e a lista de atrasadas chamam esta função
-- para não repetir a regra. Roda com as permissões de quem chama, então o RLS vale.
-- +goose StatementBegin
CREATE FUNCTION app_compra_com_saldo(p_compra uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT EXISTS (
    SELECT 1 FROM compras c
      JOIN situacoes_compra s ON s.id = c.situacao_id
      JOIN compra_itens x ON x.compra_id = c.id
    WHERE c.id = p_compra AND c.deleted_at IS NULL AND c.tipo = 'produto' AND NOT c.estoque_lancado AND s.exibir_listagem
      AND x.tipo = 'produto' AND x.quantidade > x.qtd_recebida)
$$;
-- +goose StatementEnd

SELECT app_fk_tenant();

-- +goose Down
DROP FUNCTION app_compra_com_saldo(uuid);
DROP TABLE compra_acompanhamento;
