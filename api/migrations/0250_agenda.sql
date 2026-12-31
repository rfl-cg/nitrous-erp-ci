-- AG-01..AG-06 (fase F1 da Agenda): itens próprios (compromisso, tarefa, lembrete e retorno), lembretes com hora exata e
-- preferências por usuário. Os itens do sistema (vendas, financeiro, aniversários, entregas, visitas, estoque) NÃO são copiados:
-- a Agenda os lê das tabelas de cada módulo (provedores em api/internal/agenda). Plano: docs/modulos/agenda.md.
-- +goose Up
CREATE TABLE agenda_itens (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id        uuid REFERENCES lojas(id),               -- nulo: da empresa toda
  tipo           text NOT NULL CHECK (tipo IN ('compromisso', 'tarefa', 'lembrete', 'retorno')),
  titulo         text NOT NULL CHECK (length(titulo) BETWEEN 1 AND 160),
  descricao      text NOT NULL DEFAULT '' CHECK (length(descricao) <= 2000),
  local          text NOT NULL DEFAULT '' CHECK (length(local) <= 160),
  inicio         timestamptz NOT NULL,                    -- «dia todo»: a meia-noite local do dia
  fim            timestamptz,
  dia_todo       boolean NOT NULL DEFAULT false,
  concluido_em   timestamptz,
  concluido_por  uuid REFERENCES users(id),
  resultado      text NOT NULL DEFAULT '' CHECK (length(resultado) <= 500),
  dono_id        uuid NOT NULL REFERENCES users(id),
  visibilidade   text NOT NULL DEFAULT 'equipe' CHECK (visibilidade IN ('privado', 'equipe')),
  pessoa_id      uuid REFERENCES pessoas(id),             -- o cliente do retorno
  origem_tipo    text NOT NULL DEFAULT '' CHECK (origem_tipo IN ('', 'pedido', 'pessoa', 'visita')),
  origem_id      uuid,
  deleted_at     timestamptz,
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  CHECK (fim IS NULL OR fim >= inicio)
);
CREATE INDEX agenda_itens_inicio_idx ON agenda_itens (tenant_id, inicio) WHERE deleted_at IS NULL;
CREATE INDEX agenda_itens_dono_idx ON agenda_itens (tenant_id, dono_id, inicio) WHERE deleted_at IS NULL;
CREATE INDEX agenda_itens_abertos_idx ON agenda_itens (tenant_id, dono_id) WHERE deleted_at IS NULL AND concluido_em IS NULL AND tipo IN ('tarefa', 'retorno');
CREATE INDEX agenda_itens_origem_idx ON agenda_itens (tenant_id, origem_tipo, origem_id) WHERE origem_id IS NOT NULL;
ALTER TABLE agenda_itens ENABLE ROW LEVEL SECURITY;
ALTER TABLE agenda_itens FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON agenda_itens USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- Lembretes: um por item, pessoa e canal. «disparar_em» já vem calculado (início menos a antecedência); o agendador de 1 minuto
-- acha os vencidos. A soneca cria outro lembrete do mesmo item (soneca = true).
CREATE TABLE agenda_lembretes (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  item_id      uuid NOT NULL REFERENCES agenda_itens(id) ON DELETE CASCADE,
  user_id      uuid NOT NULL REFERENCES users(id),
  antes_min    integer NOT NULL DEFAULT 0 CHECK (antes_min BETWEEN 0 AND 20160),
  canal        text NOT NULL CHECK (canal IN ('sino', 'email')),
  soneca       boolean NOT NULL DEFAULT false,
  disparar_em  timestamptz NOT NULL,
  disparado_em timestamptz,
  created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX agenda_lembretes_pendentes_idx ON agenda_lembretes (disparar_em) WHERE disparado_em IS NULL;
CREATE INDEX agenda_lembretes_item_idx ON agenda_lembretes (tenant_id, item_id);
ALTER TABLE agenda_lembretes ENABLE ROW LEVEL SECURITY;
ALTER TABLE agenda_lembretes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON agenda_lembretes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- O agendador não tem empresa de partida: o papel nitrous_sys só descobre quais empresas têm lembrete vencido (nunca lê o conteúdo).
GRANT SELECT (tenant_id, disparar_em, disparado_em) ON agenda_lembretes TO nitrous_sys;
CREATE POLICY sys_vencidos ON agenda_lembretes FOR SELECT TO nitrous_sys USING (disparado_em IS NULL);

-- Preferências da pessoa (uma linha por usuário, criada ao salvar). camadas_ocultas: o que ela desligou; o padrão é tudo ligado.
CREATE TABLE agenda_preferencias (
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  user_id          uuid NOT NULL REFERENCES users(id),
  camadas_ocultas  text[] NOT NULL DEFAULT '{}',
  visao_padrao     text NOT NULL DEFAULT 'semana' CHECK (visao_padrao IN ('dia', 'semana', 'mes', 'lista')),
  lembrete_min     integer CHECK (lembrete_min IS NULL OR lembrete_min BETWEEN 0 AND 20160), -- antecedência padrão do sino; nulo: sem lembrete
  lembrete_email   boolean NOT NULL DEFAULT false,
  updated_at       timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id)
);
ALTER TABLE agenda_preferencias ENABLE ROW LEVEL SECURITY;
ALTER TABLE agenda_preferencias FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON agenda_preferencias USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- O sino ganha a categoria «agenda».
ALTER TABLE notificacoes DROP CONSTRAINT IF EXISTS notificacoes_categoria_check;
ALTER TABLE notificacoes ADD CONSTRAINT notificacoes_categoria_check CHECK (categoria IN ('fiscal', 'estoque', 'financeiro', 'compras', 'vendas', 'sistema', 'agenda'));

-- Índices de data para os provedores de leitura (uma consulta por intervalo).
CREATE INDEX IF NOT EXISTS pedidos_prazo_entrega_idx ON pedidos (tenant_id, prazo_entrega) WHERE prazo_entrega IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS pessoas_aniversario_idx ON pessoas (tenant_id, (extract(month FROM data_nascimento)), (extract(day FROM data_nascimento))) WHERE data_nascimento IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS funcionarios_aniversario_idx ON funcionarios (tenant_id, (extract(month FROM data_nascimento)), (extract(day FROM data_nascimento))) WHERE data_nascimento IS NOT NULL AND deleted_at IS NULL;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE agenda_preferencias;
DROP TABLE agenda_lembretes;
DROP TABLE agenda_itens;
DROP INDEX IF EXISTS pedidos_prazo_entrega_idx, pessoas_aniversario_idx, funcionarios_aniversario_idx;
