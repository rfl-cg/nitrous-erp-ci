-- CRM-G04: cadências de contato. Modelos de sequência («cliente novo»: ligar no D+0, WhatsApp no D+2, visita no D+7, pós-venda no D+15)
-- aplicados a um cliente, a uma prospecção ou a uma oportunidade. Cada passo aparece na Agenda do vendedor (um provedor só leitura,
-- sem copiar nada para a agenda); o passo de mensagem só PROPÕE o envio: quem confirma é o vendedor, e só com consentimento do contato.
-- A cadência para quando há pedido, resposta, oportunidade ganha ou perdida, ou «parar» manual (rotina periódica idempotente).

-- +goose Up
CREATE TABLE crm_cadencias (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  nome        text NOT NULL CHECK (length(nome) BETWEEN 1 AND 80),
  descricao   text NOT NULL DEFAULT '' CHECK (length(descricao) <= 300),
  alvo        text NOT NULL DEFAULT 'todos' CHECK (alvo IN ('todos', 'cliente', 'prospeccao', 'oportunidade')),
  ativa       boolean NOT NULL DEFAULT true,
  created_by  uuid,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX crm_cadencias_nome_uq ON crm_cadencias (tenant_id, lower(nome));

CREATE TABLE crm_cadencia_passos (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  cadencia_id  uuid NOT NULL REFERENCES crm_cadencias(id) ON DELETE CASCADE,
  ordem        smallint NOT NULL CHECK (ordem BETWEEN 1 AND 30),
  dias_depois  smallint NOT NULL CHECK (dias_depois BETWEEN 0 AND 365), -- dias depois do início da inscrição (D+0, D+2, D+7…)
  tipo         text NOT NULL CHECK (tipo IN ('ligar', 'mensagem', 'visita', 'tarefa')),
  titulo       text NOT NULL CHECK (length(titulo) BETWEEN 1 AND 120),
  texto        text NOT NULL DEFAULT '' CHECK (length(texto) <= 1500),   -- no passo «mensagem», o texto proposto ao vendedor
  UNIQUE (tenant_id, cadencia_id, ordem)
);

CREATE TABLE crm_cadencia_inscricoes (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  cadencia_id     uuid NOT NULL REFERENCES crm_cadencias(id),
  pessoa_id       uuid REFERENCES pessoas(id),           -- o cliente (também nas inscrições de oportunidade)
  prospeccao_id   uuid REFERENCES prospeccoes(id),
  oportunidade_id uuid REFERENCES crm_oportunidades(id),
  vendedor_id     uuid NOT NULL REFERENCES funcionarios(id),
  iniciada_em     date NOT NULL,                          -- o D+0 (dia de Brasília)
  passo_atual     smallint NOT NULL DEFAULT 1,            -- ordem do passo que falta fazer
  proximo_em      date,                                   -- o dia do passo que falta; vazio quando a inscrição não está ativa
  situacao        text NOT NULL DEFAULT 'ativa' CHECK (situacao IN ('ativa', 'concluida', 'parada')),
  motivo_parada   text NOT NULL DEFAULT '' CHECK (motivo_parada IN ('', 'pedido', 'resposta', 'oportunidade_ganha', 'oportunidade_perdida', 'encerrada', 'manual')),
  feitos          smallint NOT NULL DEFAULT 0,
  pulados         smallint NOT NULL DEFAULT 0,
  created_by      uuid,
  criada_em       timestamptz NOT NULL DEFAULT now(),
  encerrada_em    timestamptz,
  CHECK ((pessoa_id IS NOT NULL) <> (prospeccao_id IS NOT NULL)),
  CHECK (oportunidade_id IS NULL OR pessoa_id IS NOT NULL),
  CHECK ((situacao = 'ativa') = (proximo_em IS NOT NULL)),
  CHECK ((situacao = 'parada') = (motivo_parada <> ''))
);
-- uma inscrição ativa por cadência e alvo (repetir a inscrição não duplica)
CREATE UNIQUE INDEX crm_cadencia_inscricoes_cliente_uq ON crm_cadencia_inscricoes (tenant_id, cadencia_id, pessoa_id)
  WHERE situacao = 'ativa' AND oportunidade_id IS NULL AND pessoa_id IS NOT NULL;
CREATE UNIQUE INDEX crm_cadencia_inscricoes_prospeccao_uq ON crm_cadencia_inscricoes (tenant_id, cadencia_id, prospeccao_id)
  WHERE situacao = 'ativa' AND prospeccao_id IS NOT NULL;
CREATE UNIQUE INDEX crm_cadencia_inscricoes_oportunidade_uq ON crm_cadencia_inscricoes (tenant_id, cadencia_id, oportunidade_id)
  WHERE situacao = 'ativa' AND oportunidade_id IS NOT NULL;
-- a Agenda e a rotina leem as ativas por vendedor e dia
CREATE INDEX crm_cadencia_inscricoes_ativas_idx ON crm_cadencia_inscricoes (tenant_id, vendedor_id, proximo_em) WHERE situacao = 'ativa';
-- FKs compostas (PERF-10): apagar cadência, cliente, prospecção, oportunidade ou vendedor não varre a tabela inteira
CREATE INDEX crm_cadencia_inscricoes_cadencia_id_fk_idx ON crm_cadencia_inscricoes (tenant_id, cadencia_id);
CREATE INDEX crm_cadencia_inscricoes_pessoa_id_fk_idx ON crm_cadencia_inscricoes (tenant_id, pessoa_id);
CREATE INDEX crm_cadencia_inscricoes_prospeccao_id_fk_idx ON crm_cadencia_inscricoes (tenant_id, prospeccao_id);
CREATE INDEX crm_cadencia_inscricoes_oportunidade_id_fk_idx ON crm_cadencia_inscricoes (tenant_id, oportunidade_id);
CREATE INDEX crm_cadencia_inscricoes_vendedor_id_fk_idx ON crm_cadencia_inscricoes (tenant_id, vendedor_id);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['crm_cadencias', 'crm_cadencia_passos', 'crm_cadencia_inscricoes'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

GRANT SELECT, INSERT, UPDATE, DELETE ON crm_cadencias, crm_cadencia_passos, crm_cadencia_inscricoes TO nitrous_app;

-- A rotina periódica enxerga, entre empresas, só quais têm inscrição ativa (sem ver quem é o cliente); o trabalho em si roda
-- sob RLS, empresa por empresa.
GRANT SELECT (tenant_id, situacao) ON crm_cadencia_inscricoes TO nitrous_sys;
CREATE POLICY sys_rotina ON crm_cadencia_inscricoes FOR SELECT TO nitrous_sys USING (situacao = 'ativa');

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE crm_cadencia_inscricoes;
DROP TABLE crm_cadencia_passos;
DROP TABLE crm_cadencias;
