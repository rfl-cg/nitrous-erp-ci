-- +goose Up
-- PRC-01: reajuste de preços em massa. `reajustes_preco` guarda uma aplicação (filtro e regra usados, quem aplicou, quando e,
-- se foi o caso, quem desfez); `reajustes_preco_itens` guarda o valor de cada item ANTES e DEPOIS, por campo (preço de venda na
-- tabela ou custo do cadastro). Quem grava o preço é o service de itens (o mesmo da ficha), então o histórico e a auditoria do item
-- enxergam a mudança; estas tabelas só dizem como desfazer. Nada é apagado: desfazer grava os valores antigos de novo.
-- Imutável: o cabeçalho só aceita o `resumo` (uma vez, ao fim da aplicação) e o «desfeito» (uma vez); os itens não mudam.
CREATE TABLE reajustes_preco (
  id               uuid PRIMARY KEY,
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  descricao        text NOT NULL DEFAULT '' CHECK (char_length(descricao) <= 200),
  filtro           jsonb NOT NULL DEFAULT '{}',
  regra            jsonb NOT NULL DEFAULT '{}',
  tabela_id        uuid REFERENCES tabelas_preco(id),
  aplicado_por     uuid NOT NULL,
  aplicado_por_nome text NOT NULL DEFAULT '',
  canal            text NOT NULL DEFAULT 'api',
  aplicado_em      timestamptz NOT NULL DEFAULT now(),
  resumo           jsonb,
  desfeito_em      timestamptz,
  desfeito_por     uuid,
  desfeito_por_nome text,
  desfeito_resumo  jsonb
);
CREATE INDEX reajustes_preco_recentes ON reajustes_preco (tenant_id, aplicado_em DESC);
ALTER TABLE reajustes_preco ENABLE ROW LEVEL SECURITY;
ALTER TABLE reajustes_preco FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON reajustes_preco USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

CREATE TABLE reajustes_preco_itens (
  id            uuid PRIMARY KEY,
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  reajuste_id   uuid NOT NULL REFERENCES reajustes_preco(id),
  item_id       uuid NOT NULL REFERENCES itens(id),
  variacao_id   uuid REFERENCES itens(id),
  campo         text NOT NULL CHECK (campo IN ('preco', 'custo')),
  valor_antes   numeric(14,4) NOT NULL,
  valor_depois  numeric(14,4) NOT NULL,
  -- o atualizado_em do item logo depois da gravação: se mudou, alguém editou o item depois e o desfazer não o toca
  versao_depois timestamptz NOT NULL,
  UNIQUE (reajuste_id, item_id, campo)
);
CREATE INDEX reajustes_preco_itens_item ON reajustes_preco_itens (tenant_id, item_id);
ALTER TABLE reajustes_preco_itens ENABLE ROW LEVEL SECURITY;
ALTER TABLE reajustes_preco_itens FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON reajustes_preco_itens USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_reajuste_preco_imutavel() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'DELETE' THEN
    RAISE EXCEPTION 'Um reajuste de preços não se apaga: desfaça-o.' USING ERRCODE = '23514';
  END IF;
  IF TG_TABLE_NAME = 'reajustes_preco_itens' THEN
    RAISE EXCEPTION 'Os valores de um reajuste de preços não mudam.' USING ERRCODE = '23514';
  END IF;
  IF (NEW.id, NEW.tenant_id, NEW.descricao, NEW.filtro, NEW.regra, NEW.tabela_id, NEW.aplicado_por, NEW.aplicado_por_nome, NEW.canal, NEW.aplicado_em)
     IS DISTINCT FROM (OLD.id, OLD.tenant_id, OLD.descricao, OLD.filtro, OLD.regra, OLD.tabela_id, OLD.aplicado_por, OLD.aplicado_por_nome, OLD.canal, OLD.aplicado_em)
     OR (OLD.resumo IS NOT NULL AND NEW.resumo IS DISTINCT FROM OLD.resumo)
     OR (OLD.desfeito_em IS NOT NULL AND (NEW.desfeito_em, NEW.desfeito_por, NEW.desfeito_por_nome, NEW.desfeito_resumo)
          IS DISTINCT FROM (OLD.desfeito_em, OLD.desfeito_por, OLD.desfeito_por_nome, OLD.desfeito_resumo)) THEN
    RAISE EXCEPTION 'Um reajuste de preços só aceita o resumo e o desfazer, uma vez cada.' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER reajustes_preco_imutavel BEFORE UPDATE OR DELETE ON reajustes_preco
  FOR EACH ROW EXECUTE FUNCTION app_reajuste_preco_imutavel();
CREATE TRIGGER reajustes_preco_itens_imutavel BEFORE UPDATE OR DELETE ON reajustes_preco_itens
  FOR EACH ROW EXECUTE FUNCTION app_reajuste_preco_imutavel();

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE reajustes_preco_itens;
DROP TABLE reajustes_preco;
DROP FUNCTION app_reajuste_preco_imutavel();
