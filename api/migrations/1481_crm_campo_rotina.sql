-- +goose Up
-- CRM de campo, fase 1 (rotina da visita): frequência de visita por cliente, roteiro gerado por ela, check-out com duração,
-- nota e pedido da visita, e o mínimo de minutos para a visita não ser «curta». Reaproveita rotas_visita/visitas da LX-05.
-- Privacidade (LGPD): nada novo de posição; o ponto continua sendo só o do check-in.

-- Com que frequência cada cliente deve ser visitado. «sugerida» guarda o que o histórico de compras indicou (o gestor ajusta).
CREATE TABLE cliente_visita_frequencia (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  pessoa_id   uuid NOT NULL REFERENCES pessoas(id),
  frequencia  text NOT NULL CHECK (frequencia IN ('semanal', 'quinzenal', 'mensal')),
  dia_semana  smallint CHECK (dia_semana BETWEEN 1 AND 6), -- 1 = segunda … 6 = sábado; vazio = o roteiro escolhe o dia mais leve
  sugerida    text CHECK (sugerida IN ('semanal', 'quinzenal', 'mensal')),
  updated_by  uuid,
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, pessoa_id)
);

ALTER TABLE rotas_visita_config ADD COLUMN visita_curta_min integer NOT NULL DEFAULT 5 CHECK (visita_curta_min BETWEEN 1 AND 120);

-- «frequencia»: rota gerada pelo roteiro (pode ser reordenada e completada); «manual»: montada pelo gestor (o roteiro só acrescenta ao fim).
ALTER TABLE rotas_visita ADD COLUMN origem text NOT NULL DEFAULT 'manual' CHECK (origem IN ('manual', 'frequencia'));

-- Visita atrasada que rolou para outro dia: a parada nova guarda o dia original; a antiga fica marcada como rolada (a história não muda).
ALTER TABLE rotas_visita_paradas ADD COLUMN data_original date;
ALTER TABLE rotas_visita_paradas ADD COLUMN rolada_em date;

-- Check-out: a duração vem do check-in; abaixo do mínimo da empresa a visita fica «curta» (marca para o supervisor, nunca bloqueia).
-- «em_andamento»: o vendedor fez o check-in e ainda não o check-out (o resultado vem no check-out).
-- «sem_checkout»: a visita ficou em andamento até o dia acabar; a próxima geração do roteiro a fecha assim. Não conta como visita feita nem como positivação; o supervisor vê a contagem.
ALTER TABLE visitas DROP CONSTRAINT visitas_resultado_check;
ALTER TABLE visitas ADD CONSTRAINT visitas_resultado_check CHECK (resultado IN ('pedido', 'sem_pedido', 'em_andamento', 'sem_checkout'));
ALTER TABLE visitas ADD COLUMN checkout_em timestamptz;
ALTER TABLE visitas ADD COLUMN duracao_s integer CHECK (duracao_s >= 0);
ALTER TABLE visitas ADD COLUMN curta boolean NOT NULL DEFAULT false;
ALTER TABLE visitas ADD COLUMN nota text NOT NULL DEFAULT '' CHECK (length(nota) <= 500);
ALTER TABLE visitas ADD COLUMN pedido_id uuid REFERENCES pedidos(id);
CREATE INDEX visitas_curtas_idx ON visitas (tenant_id, dia) WHERE curta;
CREATE INDEX visitas_pedido_id_fk_idx ON visitas (tenant_id, pedido_id);
-- positivação e cobertura leem as vendas por cliente e data
CREATE INDEX IF NOT EXISTS pedidos_cliente_venda_idx ON pedidos (tenant_id, cliente_id, data_venda) WHERE etapa = 'venda' AND deleted_at IS NULL;

ALTER TABLE cliente_visita_frequencia ENABLE ROW LEVEL SECURITY;
ALTER TABLE cliente_visita_frequencia FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON cliente_visita_frequencia USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP INDEX IF EXISTS visitas_pedido_id_fk_idx;
DROP INDEX IF EXISTS pedidos_cliente_venda_idx;
ALTER TABLE visitas DROP CONSTRAINT visitas_resultado_check;
UPDATE visitas SET resultado = 'sem_pedido', motivo_sem_pedido = 'Visita não concluída' WHERE resultado IN ('em_andamento', 'sem_checkout');
ALTER TABLE visitas ADD CONSTRAINT visitas_resultado_check CHECK (resultado IN ('pedido', 'sem_pedido'));
ALTER TABLE visitas DROP COLUMN pedido_id, DROP COLUMN nota, DROP COLUMN curta, DROP COLUMN duracao_s, DROP COLUMN checkout_em;
ALTER TABLE rotas_visita_paradas DROP COLUMN rolada_em, DROP COLUMN data_original;
ALTER TABLE rotas_visita DROP COLUMN origem;
ALTER TABLE rotas_visita_config DROP COLUMN visita_curta_min;
DROP TABLE cliente_visita_frequencia;
