-- IA-ESFORCO-62: esforço de raciocínio do modelo no chat do Assistente, escolhido pela empresa. «padrao» não manda nada ao provedor: é o
-- comportamento de antes. Os modelos que aceitam cada nível ficam no código (ai.AceitaEsforco).
-- +goose Up
ALTER TABLE ia_config ADD COLUMN esforco text NOT NULL DEFAULT 'padrao' CHECK (esforco IN ('padrao', 'rapido', 'baixo', 'alto', 'maximo'));

-- +goose Down
ALTER TABLE ia_config DROP COLUMN esforco;
