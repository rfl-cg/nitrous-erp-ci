-- +goose Up
-- CRM-G15: campos personalizados do CRM e etapas exigentes. Reaproveita o motor de campos extras que já existe (tabela campos_extras,
-- valores em jsonb validados pela definição): ganha as entidades «oportunidade» e «prospeccao», o tipo sim/não e a marca «filtrável».
-- Sem coluna dinâmica; o filtro por campo usa um índice GIN no jsonb (só os campos marcados como filtráveis podem ser filtrados).

ALTER TABLE campos_extras DROP CONSTRAINT campos_extras_entidade_check;
ALTER TABLE campos_extras ADD CONSTRAINT campos_extras_entidade_check
  CHECK (entidade IN ('cliente','fornecedor','transportadora','funcionario','produto','servico','compra','cotacao','orcamento','venda','lancamento','oportunidade','prospeccao'));
ALTER TABLE campos_extras DROP CONSTRAINT campos_extras_tipo_check;
ALTER TABLE campos_extras ADD CONSTRAINT campos_extras_tipo_check CHECK (tipo IN ('texto','numero','data','lista','multipla','cpf','cnpj','sim_nao'));
ALTER TABLE campos_extras ADD COLUMN filtravel boolean NOT NULL DEFAULT false;

ALTER TABLE crm_oportunidades ADD COLUMN campos_extras jsonb NOT NULL DEFAULT '{}';
ALTER TABLE prospeccoes ADD COLUMN campos_extras jsonb NOT NULL DEFAULT '{}';

-- Etapa exigente: campos que precisam estar preenchidos e itens de checklist que precisam ser confirmados para a oportunidade entrar nela.
ALTER TABLE crm_oport_etapas ADD COLUMN campos_exigidos uuid[] NOT NULL DEFAULT '{}';
-- itens do checklist com id estável: [{"id": "...", "texto": "..."}]; a oportunidade guarda os ids confirmados, não o texto
ALTER TABLE crm_oport_etapas ADD COLUMN checklist jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(checklist) = 'array' AND jsonb_array_length(checklist) <= 20);
-- o que foi cumprido ao entrar em cada etapa exigente: [{"etapa_id", "em", "checklist": [ids], "campos": {id: valor}}]
ALTER TABLE crm_oportunidades ADD COLUMN exigencias_cumpridas jsonb NOT NULL DEFAULT '[]';

CREATE INDEX crm_oportunidades_campos_extras_gin ON crm_oportunidades USING gin (campos_extras jsonb_path_ops);
CREATE INDEX prospeccoes_campos_extras_gin ON prospeccoes USING gin (campos_extras jsonb_path_ops);

SELECT app_fk_tenant();

-- +goose Down
DROP INDEX prospeccoes_campos_extras_gin;
DROP INDEX crm_oportunidades_campos_extras_gin;
ALTER TABLE crm_oportunidades DROP COLUMN exigencias_cumpridas;
ALTER TABLE crm_oport_etapas DROP COLUMN checklist, DROP COLUMN campos_exigidos;
ALTER TABLE prospeccoes DROP COLUMN campos_extras;
ALTER TABLE crm_oportunidades DROP COLUMN campos_extras;
DELETE FROM campos_extras WHERE entidade IN ('oportunidade','prospeccao') OR tipo = 'sim_nao';
ALTER TABLE campos_extras DROP COLUMN filtravel;
ALTER TABLE campos_extras DROP CONSTRAINT campos_extras_tipo_check;
ALTER TABLE campos_extras ADD CONSTRAINT campos_extras_tipo_check CHECK (tipo IN ('texto','numero','data','lista','multipla','cpf','cnpj'));
ALTER TABLE campos_extras DROP CONSTRAINT campos_extras_entidade_check;
ALTER TABLE campos_extras ADD CONSTRAINT campos_extras_entidade_check
  CHECK (entidade IN ('cliente','fornecedor','transportadora','funcionario','produto','servico','compra','cotacao','orcamento','venda','lancamento'));
