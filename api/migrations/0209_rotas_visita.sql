-- +goose Up
-- LX-05: rotas de visita do vendedor de campo, âncora (ponto) de cada cliente e visitas com check-in por GPS.
-- Privacidade (LGPD, decisão de 29/11/2026): da posição do vendedor se guarda SÓ o ponto do check-in, por 12 meses; nunca o trajeto.
-- Depois de 12 meses a rotina apaga latitude, longitude e precisão (e a foto) e deixa o resto da visita (data, resultado, distância).

-- Quanto vale o check-in (raio) e o que se pede na visita: por empresa. Uma linha por empresa (criada na primeira leitura).
CREATE TABLE rotas_visita_config (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  raio_padrao_m integer NOT NULL DEFAULT 150 CHECK (raio_padrao_m BETWEEN 20 AND 5000),
  precisao_max_m integer NOT NULL DEFAULT 100 CHECK (precisao_max_m BETWEEN 10 AND 1000),
  checklist     text[] NOT NULL DEFAULT ARRAY['Conferiu a gôndola e o estoque do cliente', 'Apresentou os produtos e as promoções', 'Recolheu boleto ou comprovante'],
  updated_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id)
);

-- Onde fica o cliente: o ponto do endereço (geocodificado), o que o gestor marcou no mapa ou o do primeiro check-in perto da porta.
CREATE TABLE cliente_ancoras (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  pessoa_id   uuid NOT NULL REFERENCES pessoas(id),
  lat         numeric(9,6) NOT NULL CHECK (lat BETWEEN -90 AND 90),
  lng         numeric(9,6) NOT NULL CHECK (lng BETWEEN -180 AND 180),
  origem      text NOT NULL CHECK (origem IN ('geocodificada', 'manual', 'checkin')),
  raio_m      integer CHECK (raio_m BETWEEN 20 AND 5000), -- vazio = o raio padrão da empresa
  endereco_hash text NOT NULL DEFAULT '',                  -- endereço de onde veio (muda o endereço, a âncora geocodificada fica velha)
  updated_by  uuid,
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, pessoa_id)
);

CREATE TABLE rotas_visita (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id     uuid NOT NULL REFERENCES lojas(id),
  vendedor_id uuid NOT NULL REFERENCES funcionarios(id),
  data        date NOT NULL,
  nome        text NOT NULL DEFAULT '' CHECK (length(nome) <= 80),
  serie_id    uuid,                       -- as rotas repetidas toda semana dividem a série
  km_previsto numeric(8,1),
  min_previsto integer,
  cancelada_em timestamptz,
  criada_por  uuid,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now()
);
-- uma rota por vendedor, loja e dia (a que foi cancelada não conta)
CREATE UNIQUE INDEX rotas_visita_dia_uq ON rotas_visita (tenant_id, loja_id, vendedor_id, data) WHERE cancelada_em IS NULL;
CREATE INDEX rotas_visita_data_idx ON rotas_visita (tenant_id, data);

CREATE TABLE rotas_visita_paradas (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  rota_id     uuid NOT NULL REFERENCES rotas_visita(id),
  pessoa_id   uuid NOT NULL REFERENCES pessoas(id),
  ordem       integer NOT NULL CHECK (ordem >= 1),
  minutos     integer NOT NULL DEFAULT 30 CHECK (minutos BETWEEN 5 AND 480),
  UNIQUE (rota_id, pessoa_id)
);
CREATE INDEX rotas_visita_paradas_rota ON rotas_visita_paradas (rota_id, ordem);

CREATE TABLE visitas (
  id          uuid PRIMARY KEY,           -- nasce no aparelho: reenviar o mesmo check-in não duplica
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id     uuid NOT NULL REFERENCES lojas(id),
  vendedor_id uuid NOT NULL REFERENCES funcionarios(id),
  user_id     uuid,
  pessoa_id   uuid NOT NULL REFERENCES pessoas(id),
  rota_id     uuid REFERENCES rotas_visita(id),
  parada_id   uuid REFERENCES rotas_visita_paradas(id),
  dia         date NOT NULL,              -- o dia da visita em Brasília
  checkin_em  timestamptz NOT NULL,
  recebido_em timestamptz NOT NULL DEFAULT now(),
  lat         numeric(9,6),
  lng         numeric(9,6),
  precisao_m  numeric(8,1),
  ponto_guardado boolean NOT NULL DEFAULT false,
  ponto_apagado_em timestamptz,
  distancia_m integer,
  raio_m      integer NOT NULL,
  status      text NOT NULL CHECK (status IN ('normal', 'contestada')),
  motivo      text NOT NULL DEFAULT '' CHECK (motivo IN ('', 'fora_do_raio', 'gps_impreciso', 'sem_gps', 'sem_ancora', 'ancora_nova', 'ancora_corrigida')),
  justificativa text NOT NULL DEFAULT '' CHECK (length(justificativa) <= 500),
  checklist   jsonb NOT NULL DEFAULT '[]',
  resultado   text NOT NULL CHECK (resultado IN ('pedido', 'sem_pedido')),
  motivo_sem_pedido text NOT NULL DEFAULT '' CHECK (length(motivo_sem_pedido) <= 80),
  proxima_visita date,
  foto_key    text,
  ancora_pedida boolean NOT NULL DEFAULT false,
  revisao     text CHECK (revisao IN ('aceita', 'mantida')),
  revisada_por uuid,
  revisada_em timestamptz,
  revisao_obs text NOT NULL DEFAULT '' CHECK (length(revisao_obs) <= 500),
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX visitas_dia_idx ON visitas (tenant_id, dia);
CREATE INDEX visitas_vendedor_idx ON visitas (tenant_id, vendedor_id, dia);
CREATE INDEX visitas_pessoa_idx ON visitas (tenant_id, pessoa_id, checkin_em DESC);
CREATE INDEX visitas_rota_idx ON visitas (rota_id);
CREATE INDEX visitas_contestadas_idx ON visitas (tenant_id, dia) WHERE status = 'contestada' AND revisao IS NULL;

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['rotas_visita_config', 'cliente_ancoras', 'rotas_visita', 'rotas_visita_paradas', 'visitas'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- A rotina diária de retenção enxerga, entre empresas, só quais têm ponto de check-in com mais de 12 meses (sem ver a coordenada);
-- o apagamento em si roda sob RLS, empresa por empresa.
GRANT SELECT (tenant_id, checkin_em, ponto_guardado) ON visitas TO nitrous_sys;
CREATE POLICY sys_retencao ON visitas FOR SELECT TO nitrous_sys
  USING (ponto_guardado AND checkin_em < now() - interval '12 months');

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE visitas;
DROP TABLE rotas_visita_paradas;
DROP TABLE rotas_visita;
DROP TABLE cliente_ancoras;
DROP TABLE rotas_visita_config;
