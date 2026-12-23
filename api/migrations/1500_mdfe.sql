-- MDFE-01: MDF-e (modelo 58) da carga de entrega. Os dados fiscais do veículo, os manifestos (um por carga e emissão), as NF-e
-- que cada um leva e os eventos (encerramento, cancelamento, inclusão de condutor). A numeração usa fiscal_numeracoes, como a
-- NF-e e a NFC-e: o modelo 58 passa a ser aceito ali. Por ora só em homologação (o bloqueio da produção é do código).
-- +goose Up
ALTER TABLE fiscal_numeracoes DROP CONSTRAINT fiscal_numeracoes_modelo_check;
ALTER TABLE fiscal_numeracoes ADD CONSTRAINT fiscal_numeracoes_modelo_check CHECK (modelo IN (55, 58, 65));

-- Os veículos do manifesto são os veículos das entregas (ENT-02, entrega_veiculos): só ganham os dados fiscais, todos opcionais
-- (a emissão do MDF-e é que exige tara, tipo de rodado e carroceria).
ALTER TABLE entrega_veiculos
  ADD COLUMN uf              text NOT NULL DEFAULT '' CHECK (uf ~ '^([A-Z]{2})?$'),
  ADD COLUMN renavam         text NOT NULL DEFAULT '' CHECK (renavam ~ '^([0-9]{9,11})?$'),
  ADD COLUMN rntrc           text NOT NULL DEFAULT '' CHECK (rntrc ~ '^([0-9]{8})?$'),
  ADD COLUMN tara_kg         int NOT NULL DEFAULT 0 CHECK (tara_kg BETWEEN 0 AND 999999),
  ADD COLUMN capacidade_kg   int NOT NULL DEFAULT 0 CHECK (capacidade_kg BETWEEN 0 AND 999999),
  ADD COLUMN capacidade_m3   int NOT NULL DEFAULT 0 CHECK (capacidade_m3 BETWEEN 0 AND 999),
  ADD COLUMN tipo_rodado     text NOT NULL DEFAULT '05' CHECK (tipo_rodado IN ('01','02','03','04','05','06')),
  ADD COLUMN tipo_carroceria text NOT NULL DEFAULT '02' CHECK (tipo_carroceria IN ('00','01','02','03','04','05')),
  ADD COLUMN reboque         boolean NOT NULL DEFAULT false;

CREATE TABLE mdfe_documentos (
  id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id              uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id                uuid NOT NULL REFERENCES lojas(id),
  entrega_id             uuid REFERENCES entregas(id) ON DELETE SET NULL,
  veiculo_id             uuid REFERENCES entrega_veiculos(id) ON DELETE SET NULL,
  funcionario_id         uuid REFERENCES funcionarios(id) ON DELETE SET NULL,
  serie                  int NOT NULL CHECK (serie BETWEEN 0 AND 999),
  numero                 bigint NOT NULL CHECK (numero > 0),
  ambiente               smallint NOT NULL DEFAULT 2 CHECK (ambiente IN (1, 2)),
  status                 text NOT NULL DEFAULT 'pendente' CHECK (status IN ('pendente', 'autorizado', 'rejeitado', 'encerrado', 'cancelado')),
  chave                  text,
  codigo_numerico        text NOT NULL,
  cstat                  int,
  motivo                 text NOT NULL DEFAULT '',
  protocolo              text,
  protocolo_encerramento text,
  protocolo_cancelamento text,
  uf_inicio              text NOT NULL,
  uf_fim                 text NOT NULL,
  placa                  text NOT NULL,
  reboques               text[] NOT NULL DEFAULT '{}',
  condutores             jsonb NOT NULL DEFAULT '[]',
  lacres                 text[] NOT NULL DEFAULT '{}',
  peso_kg                numeric(14,4) NOT NULL CHECK (peso_kg > 0),
  valor_carga            numeric(14,2) NOT NULL CHECK (valor_carga > 0),
  qtd_nfe                int NOT NULL CHECK (qtd_nfe > 0),
  simulado               boolean NOT NULL DEFAULT false,
  xml                    text,
  xml_proc               text,
  emissao                timestamptz NOT NULL DEFAULT now(),
  autorizado_em          timestamptz,
  encerrado_em           timestamptz,
  cancelado_em           timestamptz,
  criado_por             uuid,
  created_at             timestamptz NOT NULL DEFAULT now(),
  updated_at             timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, loja_id, serie, ambiente, numero)
);
CREATE UNIQUE INDEX mdfe_documentos_chave_uq ON mdfe_documentos (tenant_id, chave) WHERE chave IS NOT NULL;
CREATE INDEX mdfe_documentos_lista ON mdfe_documentos (tenant_id, loja_id, created_at DESC);
CREATE INDEX mdfe_documentos_entrega ON mdfe_documentos (tenant_id, entrega_id);
ALTER TABLE mdfe_documentos ENABLE ROW LEVEL SECURITY;
ALTER TABLE mdfe_documentos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mdfe_documentos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- As NF-e do manifesto, agrupadas pelo município de descarregamento (o do destinatário da nota).
CREATE TABLE mdfe_itens (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  mdfe_id          uuid NOT NULL REFERENCES mdfe_documentos(id) ON DELETE CASCADE,
  nota_id          uuid REFERENCES notas_fiscais(id) ON DELETE SET NULL,
  chave            text NOT NULL,
  municipio_codigo text NOT NULL,
  municipio_nome   text NOT NULL,
  uf               text NOT NULL,
  valor            numeric(14,2) NOT NULL DEFAULT 0,
  UNIQUE (mdfe_id, chave)
);
CREATE INDEX mdfe_itens_mdfe ON mdfe_itens (tenant_id, mdfe_id);
CREATE INDEX mdfe_itens_nota ON mdfe_itens (tenant_id, nota_id);
ALTER TABLE mdfe_itens ENABLE ROW LEVEL SECURITY;
ALTER TABLE mdfe_itens FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mdfe_itens USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

CREATE TABLE mdfe_eventos (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  mdfe_id    uuid NOT NULL REFERENCES mdfe_documentos(id) ON DELETE CASCADE,
  tipo       text NOT NULL CHECK (tipo IN ('110111', '110112', '110114')),
  sequencia  int NOT NULL CHECK (sequencia >= 1),
  aceito     boolean NOT NULL,
  cstat      int,
  motivo     text NOT NULL DEFAULT '',
  protocolo  text,
  dados      jsonb NOT NULL DEFAULT '{}',
  xml_proc   text,
  criado_por uuid,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX mdfe_eventos_mdfe ON mdfe_eventos (tenant_id, mdfe_id, created_at);
-- um evento aceito por (manifesto, tipo, sequência): dois «Encerrar» ao mesmo tempo não registram duas vezes
CREATE UNIQUE INDEX mdfe_eventos_aceito_unico ON mdfe_eventos (mdfe_id, tipo, sequencia) WHERE aceito;
ALTER TABLE mdfe_eventos ENABLE ROW LEVEL SECURITY;
ALTER TABLE mdfe_eventos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mdfe_eventos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE mdfe_eventos;
DROP TABLE mdfe_itens;
DROP TABLE mdfe_documentos;
ALTER TABLE entrega_veiculos DROP COLUMN uf, DROP COLUMN renavam, DROP COLUMN rntrc, DROP COLUMN tara_kg, DROP COLUMN capacidade_kg, DROP COLUMN capacidade_m3, DROP COLUMN tipo_rodado, DROP COLUMN tipo_carroceria, DROP COLUMN reboque;
ALTER TABLE fiscal_numeracoes DROP CONSTRAINT fiscal_numeracoes_modelo_check;
ALTER TABLE fiscal_numeracoes ADD CONSTRAINT fiscal_numeracoes_modelo_check CHECK (modelo IN (55, 65));
