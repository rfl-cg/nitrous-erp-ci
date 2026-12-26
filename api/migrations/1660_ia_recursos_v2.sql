-- IA-V2: recursos novos do Assistente ligados por empresa (resultados enxutos, resposta em tempo real, fontes, sugestões, joinha, resumo de histórico, memória,
-- ferramentas sob demanda). Tudo nasce desligado: lista vazia = o Assistente se comporta como antes. Os nomes válidos ficam no código (iagasto.RecursosV2).
-- +goose Up
ALTER TABLE ia_config ADD COLUMN recursos_v2 text[] NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE ia_config DROP COLUMN recursos_v2;
