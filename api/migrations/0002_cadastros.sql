-- +goose Up
-- Módulo Cadastros: pessoas (clientes, fornecedores, transportadoras), funcionários e opções auxiliares.

CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE TABLE tipos_contato (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  nome        text NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);

CREATE TABLE tipos_endereco (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  nome        text NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);

CREATE TABLE campos_extras (
  id           uuid PRIMARY KEY,
  tenant_id    uuid NOT NULL REFERENCES tenants(id),
  entidade     text NOT NULL CHECK (entidade IN ('cliente','fornecedor','transportadora','funcionario')),
  nome         text NOT NULL,
  tipo         text NOT NULL CHECK (tipo IN ('texto','numero','data','lista')),
  opcoes       text[] NOT NULL DEFAULT '{}',
  obrigatorio  boolean NOT NULL DEFAULT false,
  ordem        int NOT NULL DEFAULT 0,
  created_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, entidade, nome)
);

CREATE TABLE funcionarios (
  id                   uuid PRIMARY KEY,
  tenant_id            uuid NOT NULL REFERENCES tenants(id),
  codigo               bigint NOT NULL,
  nome                 text NOT NULL,
  cpf                  text,
  rg                   text,
  data_nascimento      date,
  sexo                 text CHECK (sexo IN ('M','F','O')),
  email                text,
  ativo                boolean NOT NULL DEFAULT true,
  observacoes          text,
  comissao_pct         numeric(5,2),
  comissao_liberacao   text NOT NULL DEFAULT 'parcial' CHECK (comissao_liberacao IN ('parcial','integral')),
  desconto_max_pct     numeric(5,2) NOT NULL DEFAULT 100,
  codigo_gerente_hash  text,
  hora_entrada         time NOT NULL DEFAULT '00:00',
  inicio_almoco        time NOT NULL DEFAULT '12:00',
  fim_almoco           time NOT NULL DEFAULT '12:00',
  hora_saida           time NOT NULL DEFAULT '23:59',
  dias_permitidos      smallint NOT NULL DEFAULT 127,
  telefone             text,
  celular1             text,
  celular2             text,
  cep                  text,
  logradouro           text,
  numero               text,
  complemento          text,
  bairro               text,
  cidade               text,
  uf                   text,
  foto_key             text,
  campos_extras        jsonb NOT NULL DEFAULT '{}',
  user_id              uuid REFERENCES users(id),
  deleted_at           timestamptz,
  created_by           uuid,
  created_at           timestamptz NOT NULL DEFAULT now(),
  updated_at           timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, codigo)
);
CREATE UNIQUE INDEX funcionarios_user_uq ON funcionarios (user_id) WHERE user_id IS NOT NULL;

CREATE TABLE funcionario_lojas (
  tenant_id       uuid NOT NULL REFERENCES tenants(id),
  funcionario_id  uuid NOT NULL REFERENCES funcionarios(id) ON DELETE CASCADE,
  loja_id         uuid NOT NULL REFERENCES lojas(id) ON DELETE CASCADE,
  PRIMARY KEY (funcionario_id, loja_id)
);

CREATE TABLE pessoas (
  id                      uuid PRIMARY KEY,
  tenant_id               uuid NOT NULL REFERENCES tenants(id),
  papel                   text NOT NULL CHECK (papel IN ('cliente','fornecedor','transportadora')),
  codigo                  bigint NOT NULL,
  tipo_pessoa             text NOT NULL CHECK (tipo_pessoa IN ('PF','PJ','EX')),
  ativo                   boolean NOT NULL DEFAULT true,
  nome                    text NOT NULL,
  razao_social            text,
  documento               text,
  rg                      text,
  data_nascimento         date,
  ie                      text,
  ie_isento               boolean NOT NULL DEFAULT false,
  tipo_contribuinte       smallint CHECK (tipo_contribuinte IN (1,2,9)),
  im                      text,
  suframa                 text,
  responsavel             text,
  email                   text,
  telefone                text,
  celular                 text,
  fax                     text,
  site                    text,
  pais                    text NOT NULL DEFAULT 'Brasil',
  vendedor_id             uuid REFERENCES funcionarios(id),
  limite_credito          numeric(14,2),
  permite_exceder_limite  boolean NOT NULL DEFAULT false,
  foto_key                text,
  observacoes             text,
  campos_extras           jsonb NOT NULL DEFAULT '{}',
  busca                   text NOT NULL DEFAULT '',
  deleted_at              timestamptz,
  created_by              uuid,
  created_at              timestamptz NOT NULL DEFAULT now(),
  updated_at              timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, papel, codigo)
);
CREATE UNIQUE INDEX pessoas_documento_uq ON pessoas (tenant_id, papel, documento) WHERE documento IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX pessoas_lista_idx ON pessoas (tenant_id, papel, nome) WHERE deleted_at IS NULL;
CREATE INDEX pessoas_busca_trgm ON pessoas USING gin (busca gin_trgm_ops);

CREATE TABLE pessoa_enderecos (
  id                uuid PRIMARY KEY,
  tenant_id         uuid NOT NULL REFERENCES tenants(id),
  pessoa_id         uuid NOT NULL REFERENCES pessoas(id) ON DELETE CASCADE,
  tipo_endereco_id  uuid REFERENCES tipos_endereco(id) ON DELETE SET NULL,
  principal         boolean NOT NULL DEFAULT false,
  cep               text,
  logradouro        text,
  numero            text,
  complemento       text,
  bairro            text,
  cidade            text,
  uf                text,
  ordem             int NOT NULL DEFAULT 0
);
CREATE INDEX ON pessoa_enderecos (pessoa_id);

CREATE TABLE pessoa_contatos (
  id               uuid PRIMARY KEY,
  tenant_id        uuid NOT NULL REFERENCES tenants(id),
  pessoa_id        uuid NOT NULL REFERENCES pessoas(id) ON DELETE CASCADE,
  tipo_contato_id  uuid REFERENCES tipos_contato(id) ON DELETE SET NULL,
  nome             text,
  valor            text NOT NULL,
  observacao       text,
  ordem            int NOT NULL DEFAULT 0
);
CREATE INDEX ON pessoa_contatos (pessoa_id);

CREATE TABLE anexos (
  id           uuid PRIMARY KEY,
  tenant_id    uuid NOT NULL REFERENCES tenants(id),
  entidade     text NOT NULL,
  entidade_id  uuid NOT NULL,
  nome         text NOT NULL,
  mime         text NOT NULL,
  tamanho      bigint NOT NULL,
  storage_key  text NOT NULL,
  created_by   uuid,
  created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON anexos (tenant_id, entidade, entidade_id);

CREATE TABLE importacoes (
  id            uuid PRIMARY KEY,
  tenant_id     uuid NOT NULL REFERENCES tenants(id),
  entidade      text NOT NULL,
  arquivo       text NOT NULL,
  status        text NOT NULL CHECK (status IN ('mapeamento','concluida','erro')),
  colunas       text[] NOT NULL DEFAULT '{}',
  mapeamento    jsonb NOT NULL DEFAULT '{}',
  linhas        jsonb NOT NULL DEFAULT '[]',
  total         int NOT NULL DEFAULT 0,
  importados    int NOT NULL DEFAULT 0,
  erros         jsonb NOT NULL DEFAULT '[]',
  created_by    uuid,
  created_at    timestamptz NOT NULL DEFAULT now(),
  concluida_at  timestamptz
);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['tipos_contato','tipos_endereco','campos_extras','funcionarios','funcionario_lojas','pessoas','pessoa_enderecos','pessoa_contatos','anexos','importacoes'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    GRANT USAGE ON SCHEMA public TO nitrous_app;
    GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO nitrous_app;
    REVOKE ALL ON goose_db_version FROM nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE importacoes, anexos, pessoa_contatos, pessoa_enderecos, pessoas, funcionario_lojas, funcionarios, campos_extras, tipos_endereco, tipos_contato;
