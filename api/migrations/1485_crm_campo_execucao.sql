-- +goose Up
-- CRM de campo, fase 3 (execução no ponto de venda do cliente; NÃO é o PDV/Balcão extinto): campanhas com checklist de presença e
-- pesquisa rápida montadas pelo supervisor, e a execução que o vendedor faz na visita (respostas e fotos de gôndola).
-- LGPD: as fotos são só de produtos e gôndolas (a tela avisa o vendedor); ficam no banco como as provas de entrega.
-- A execução e a foto nascem no aparelho com id próprio (uuid): reenviar o mesmo id nunca duplica (fila sem sinal).

CREATE TABLE crm_exec_campanhas (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  nome       text NOT NULL CHECK (length(nome) BETWEEN 1 AND 60),
  ativa      boolean NOT NULL DEFAULT true,
  inicio     date,
  fim        date,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz
);

-- «presenca»: o produto ou material está na gôndola (presente ou ausente; ausente conta como ruptura).
-- «preco»: preço digitado (ex.: do concorrente); «numero»: quantidade (ex.: frentes); «escolha»: uma das opções; «sim_nao».
CREATE TABLE crm_exec_itens (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  campanha_id uuid NOT NULL REFERENCES crm_exec_campanhas(id),
  tipo        text NOT NULL CHECK (tipo IN ('presenca', 'preco', 'numero', 'escolha', 'sim_nao')),
  texto       text NOT NULL CHECK (length(texto) BETWEEN 1 AND 160),
  opcoes      text[] NOT NULL DEFAULT '{}',
  obrigatorio boolean NOT NULL DEFAULT false,
  ordem       smallint NOT NULL DEFAULT 0,
  ativo       boolean NOT NULL DEFAULT true,
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX crm_exec_itens_campanha_idx ON crm_exec_itens (tenant_id, campanha_id, ordem);

CREATE TABLE crm_execucoes (
  id           uuid PRIMARY KEY,
  tenant_id    uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  campanha_id  uuid NOT NULL REFERENCES crm_exec_campanhas(id),
  pessoa_id    uuid NOT NULL REFERENCES pessoas(id),
  vendedor_id  uuid NOT NULL REFERENCES funcionarios(id),
  visita_id    uuid REFERENCES visitas(id),
  status       text NOT NULL DEFAULT 'rascunho' CHECK (status IN ('rascunho', 'concluida')),
  iniciada_em  timestamptz NOT NULL DEFAULT now(),
  concluida_em timestamptz,
  nota         text NOT NULL DEFAULT '' CHECK (length(nota) <= 500),
  ausentes     smallint NOT NULL DEFAULT 0, -- itens de presença marcados ausentes (ruptura)
  pendentes    smallint NOT NULL DEFAULT 0, -- itens de presença sem resposta
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX crm_execucoes_cliente_idx ON crm_execucoes (tenant_id, pessoa_id, iniciada_em DESC);
CREATE INDEX crm_execucoes_vendedor_idx ON crm_execucoes (tenant_id, vendedor_id, iniciada_em DESC);
CREATE INDEX crm_execucoes_campanha_id_fk_idx ON crm_execucoes (tenant_id, campanha_id);
CREATE INDEX crm_execucoes_visita_id_fk_idx ON crm_execucoes (tenant_id, visita_id);

CREATE TABLE crm_exec_respostas (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  execucao_id uuid NOT NULL REFERENCES crm_execucoes(id) ON DELETE CASCADE,
  item_id     uuid NOT NULL REFERENCES crm_exec_itens(id),
  presenca    text CHECK (presenca IN ('presente', 'ausente')),
  valor_num   numeric(14,2),
  valor_texto text NOT NULL DEFAULT '' CHECK (length(valor_texto) <= 160),
  UNIQUE (execucao_id, item_id)
);
CREATE INDEX crm_exec_respostas_item_id_fk_idx ON crm_exec_respostas (tenant_id, item_id);

CREATE TABLE crm_exec_fotos (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  execucao_id uuid NOT NULL REFERENCES crm_execucoes(id) ON DELETE CASCADE,
  legenda     text NOT NULL DEFAULT '' CHECK (length(legenda) <= 60),
  foto        bytea NOT NULL CHECK (octet_length(foto) BETWEEN 3 AND 614400), -- até 600 KB, o teto do servidor (como 0215_prospeccoes)
  foto_tipo   text NOT NULL,
  tirada_em   timestamptz NOT NULL DEFAULT now(),
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX crm_exec_fotos_execucao_idx ON crm_exec_fotos (tenant_id, execucao_id);

ALTER TABLE crm_exec_campanhas ENABLE ROW LEVEL SECURITY;
ALTER TABLE crm_exec_campanhas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON crm_exec_campanhas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
ALTER TABLE crm_exec_itens ENABLE ROW LEVEL SECURITY;
ALTER TABLE crm_exec_itens FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON crm_exec_itens USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
ALTER TABLE crm_execucoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE crm_execucoes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON crm_execucoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
ALTER TABLE crm_exec_respostas ENABLE ROW LEVEL SECURITY;
ALTER TABLE crm_exec_respostas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON crm_exec_respostas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
ALTER TABLE crm_exec_fotos ENABLE ROW LEVEL SECURITY;
ALTER TABLE crm_exec_fotos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON crm_exec_fotos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE crm_exec_fotos;
DROP TABLE crm_exec_respostas;
DROP TABLE crm_execucoes;
DROP TABLE crm_exec_itens;
DROP TABLE crm_exec_campanhas;
