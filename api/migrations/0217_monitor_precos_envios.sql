-- LX-09: monitor de preços dos concorrentes. Empresas concorrentes, envios de encarte (foto, PDF, print, texto ou lançamento à mão),
-- as páginas enviadas e o teto diário de gasto de IA. A IA só lê: nada vira preço antes da conferência humana (monitor_precos, 0218).
-- +goose Up
CREATE TABLE monitor_config (
  tenant_id            uuid PRIMARY KEY DEFAULT app_tenant() REFERENCES tenants(id),
  -- teto diário de gasto de IA da empresa, em micro-dólares (1 US$ = 1.000.000); o padrão é US$ 1,00 por dia
  teto_diario_microusd bigint NOT NULL DEFAULT 1000000 CHECK (teto_diario_microusd >= 0),
  atualizado_em        timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE monitor_empresas (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  nome       text NOT NULL CHECK (btrim(nome) <> ''),
  ativo      boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX monitor_empresas_nome_uq ON monitor_empresas (tenant_id, lower(nome));

CREATE TABLE monitor_envios (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  empresa_id       uuid NOT NULL REFERENCES monitor_empresas(id),
  tipo             text NOT NULL CHECK (tipo IN ('foto', 'pdf', 'print', 'texto', 'manual')),
  status           text NOT NULL DEFAULT 'rascunho' CHECK (status IN ('rascunho', 'lido', 'gravado', 'descartado')),
  valido_de        date,
  valido_ate       date,
  texto            text NOT NULL DEFAULT '',
  -- as linhas que a IA leu, à espera da conferência (corrigidas na tela, só viram preço ao gravar)
  linhas           jsonb NOT NULL DEFAULT '[]',
  linhas_lidas     int NOT NULL DEFAULT 0,
  linhas_gravadas  int NOT NULL DEFAULT 0,
  provedor         text NOT NULL DEFAULT '',
  modelo           text NOT NULL DEFAULT '',
  tokens_entrada   int NOT NULL DEFAULT 0,
  tokens_saida     int NOT NULL DEFAULT 0,
  custo_microusd   bigint NOT NULL DEFAULT 0,
  aviso            text NOT NULL DEFAULT '',
  lendo_desde      timestamptz, -- leitura por IA em andamento (trava o clique duplo; vence em 3 minutos)
  -- o teto diário conta pelo dia da leitura (lido_em), não pelo da criação do envio; enquanto a IA responde, reserva_microusd segura o
  -- pior caso do custo (some ao acertar o custo real, ou quando a leitura vence)
  lido_em          timestamptz,
  reserva_microusd bigint NOT NULL DEFAULT 0 CHECK (reserva_microusd >= 0),
  criado_por       uuid,
  criado_por_nome  text NOT NULL DEFAULT '',
  created_at       timestamptz NOT NULL DEFAULT now(),
  gravado_em       timestamptz
);
CREATE INDEX monitor_envios_recentes ON monitor_envios (tenant_id, created_at DESC);
-- a soma do dia (teto de IA) só olha os envios que foram lidos
CREATE INDEX monitor_envios_gasto ON monitor_envios (tenant_id, lido_em) WHERE lido_em IS NOT NULL;

CREATE TABLE monitor_envio_arquivos (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  envio_id   uuid NOT NULL REFERENCES monitor_envios(id) ON DELETE CASCADE,
  ordem      int NOT NULL,
  nome       text NOT NULL DEFAULT '',
  mime       text NOT NULL,
  tamanho    int NOT NULL,
  chave      text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (envio_id, ordem)
);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['monitor_config', 'monitor_empresas', 'monitor_envios', 'monitor_envio_arquivos'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE monitor_envio_arquivos;
DROP TABLE monitor_envios;
DROP TABLE monitor_empresas;
DROP TABLE monitor_config;
