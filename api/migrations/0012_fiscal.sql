-- +goose Up
-- Etapa 5 (X-03 e X-04): cadastros fiscais (dados fiscais da loja, certificado A1, naturezas de operação,
-- grupos de tributação) e notas fiscais em rascunho (NF-e 55, NFC-e 65), notas de compras (manifesto).
-- Nada aqui fala com a SEFAZ: a emissão entra na X-05.

-- Dados fiscais, numeração, ambiente e CSC de cada loja (um CNPJ).
CREATE TABLE fiscal_lojas (
  tenant_id                    uuid NOT NULL REFERENCES tenants(id),
  loja_id                      uuid PRIMARY KEY REFERENCES lojas(id) ON DELETE CASCADE,
  fantasia                     text NOT NULL DEFAULT '',
  ie                           text NOT NULL DEFAULT '',
  im                           text NOT NULL DEFAULT '',
  cnae                         text NOT NULL DEFAULT '',
  crt                          smallint NOT NULL DEFAULT 1 CHECK (crt IN (1,2,3)),
  cep                          text NOT NULL DEFAULT '',
  logradouro                   text NOT NULL DEFAULT '',
  numero                       text NOT NULL DEFAULT '',
  complemento                  text NOT NULL DEFAULT '',
  bairro                       text NOT NULL DEFAULT '',
  cidade                       text NOT NULL DEFAULT '',
  uf                           text NOT NULL DEFAULT '',
  codigo_municipio             text NOT NULL DEFAULT '',
  telefone                     text NOT NULL DEFAULT '',
  email                        text NOT NULL DEFAULT '',
  nfe_ambiente                 smallint NOT NULL DEFAULT 2 CHECK (nfe_ambiente IN (1,2)),
  nfe_serie                    int NOT NULL DEFAULT 1 CHECK (nfe_serie BETWEEN 0 AND 999),
  nfe_ultimo                   bigint NOT NULL DEFAULT 0 CHECK (nfe_ultimo >= 0),
  nfe_icms_fora_base_piscofins boolean NOT NULL DEFAULT false,
  nfe_danfe_simplificado       boolean NOT NULL DEFAULT false,
  nfe_info_complementar        text NOT NULL DEFAULT '',
  nfce_ambiente                smallint NOT NULL DEFAULT 2 CHECK (nfce_ambiente IN (1,2)),
  nfce_serie                   int NOT NULL DEFAULT 2 CHECK (nfce_serie BETWEEN 0 AND 999),
  nfce_ultimo                  bigint NOT NULL DEFAULT 0 CHECK (nfce_ultimo >= 0),
  nfce_id_token                text NOT NULL DEFAULT '',
  nfce_csc_cifrado             bytea,
  nfce_info_complementar       text NOT NULL DEFAULT '',
  xml_autorizados              text[] NOT NULL DEFAULT '{}',
  updated_at                   timestamptz NOT NULL DEFAULT now()
);

-- Certificado A1 da loja. O arquivo e a senha só existem cifrados (AES-GCM, chave NITROUS_FISCAL_KEY).
CREATE TABLE fiscal_certificados (
  tenant_id       uuid NOT NULL REFERENCES tenants(id),
  loja_id         uuid PRIMARY KEY REFERENCES lojas(id) ON DELETE CASCADE,
  tipo            text NOT NULL DEFAULT 'A1' CHECK (tipo = 'A1'),
  titular         text NOT NULL,
  documento       text NOT NULL DEFAULT '',
  valido_de       timestamptz NOT NULL,
  valido_ate      timestamptz NOT NULL,
  impressao       text NOT NULL,
  pfx_cifrado     bytea NOT NULL,
  senha_cifrada   bytea NOT NULL,
  enviado_por     text,
  created_at      timestamptz NOT NULL DEFAULT now()
);

-- Grupo de tributação: regras de ICMS, IPI, PIS, COFINS e IBS/CBS; regras por estado de destino.
CREATE TABLE fiscal_grupos (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  nome        text NOT NULL,
  regras      jsonb NOT NULL DEFAULT '[]',
  created_by  uuid,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);

CREATE TABLE fiscal_naturezas (
  id                  uuid PRIMARY KEY,
  tenant_id           uuid NOT NULL REFERENCES tenants(id),
  nome                text NOT NULL,
  padrao              text NOT NULL DEFAULT '' CHECK (padrao IN ('','venda','venda_contribuinte','cupom_fiscal','compra','transferencia')),
  tipo                text NOT NULL DEFAULT 'saida' CHECK (tipo IN ('entrada','saida')),
  finalidade          smallint NOT NULL DEFAULT 1 CHECK (finalidade BETWEEN 1 AND 4),
  consumidor_final    boolean NOT NULL DEFAULT true,
  atendimento         smallint NOT NULL DEFAULT 0 CHECK (atendimento BETWEEN 0 AND 9),
  grupo_id            uuid NOT NULL REFERENCES fiscal_grupos(id),
  cfop_interno        text NOT NULL,
  cfop_interestadual  text NOT NULL,
  info_complementar   text NOT NULL DEFAULT '',
  lojas               uuid[] NOT NULL DEFAULT '{}',
  created_by          uuid,
  created_at          timestamptz NOT NULL DEFAULT now(),
  updated_at          timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);
CREATE UNIQUE INDEX fiscal_naturezas_padrao_uq ON fiscal_naturezas (tenant_id, padrao) WHERE padrao <> '';

CREATE TABLE notas_fiscais (
  id                 uuid PRIMARY KEY,
  tenant_id          uuid NOT NULL REFERENCES tenants(id),
  loja_id            uuid NOT NULL REFERENCES lojas(id),
  modelo             smallint NOT NULL CHECK (modelo IN (55,65)),
  serie              int NOT NULL DEFAULT 1,
  numero             bigint NOT NULL CHECK (numero > 0),
  origem             text NOT NULL DEFAULT 'manual' CHECK (origem IN ('manual','venda','transferencia','importada')),
  status             text NOT NULL DEFAULT 'rascunho' CHECK (status IN ('rascunho','autorizada','cancelada','rejeitada','denegada','inutilizada')),
  ambiente           smallint NOT NULL DEFAULT 2 CHECK (ambiente IN (1,2)),
  natureza_id        uuid REFERENCES fiscal_naturezas(id) ON DELETE SET NULL,
  natureza_nome      text NOT NULL DEFAULT '',
  tipo_operacao      smallint NOT NULL DEFAULT 1 CHECK (tipo_operacao IN (0,1)),
  finalidade         smallint NOT NULL DEFAULT 1 CHECK (finalidade BETWEEN 1 AND 4),
  consumidor_final   boolean NOT NULL DEFAULT true,
  presenca           smallint NOT NULL DEFAULT 1 CHECK (presenca BETWEEN 0 AND 9),
  forma_emissao      smallint NOT NULL DEFAULT 1,
  destino            smallint NOT NULL DEFAULT 1 CHECK (destino BETWEEN 1 AND 3),
  emissao            timestamptz NOT NULL DEFAULT now(),
  data_saida         timestamptz,
  pedido_id          uuid REFERENCES pedidos(id) ON DELETE SET NULL,
  transferencia_id   uuid REFERENCES transferencias(id) ON DELETE SET NULL,
  destinatario_id    uuid REFERENCES pessoas(id) ON DELETE SET NULL,
  destinatario       jsonb,
  nfe_referenciadas  text[] NOT NULL DEFAULT '{}',
  transporte         jsonb NOT NULL DEFAULT '{}',
  pagamentos         jsonb NOT NULL DEFAULT '[]',
  info_complementar  text NOT NULL DEFAULT '',
  info_fisco         text NOT NULL DEFAULT '',
  total_produtos     numeric(14,2) NOT NULL DEFAULT 0,
  total_frete        numeric(14,2) NOT NULL DEFAULT 0,
  total_seguro       numeric(14,2) NOT NULL DEFAULT 0,
  total_desconto     numeric(14,2) NOT NULL DEFAULT 0,
  total_outras       numeric(14,2) NOT NULL DEFAULT 0,
  total_bc_icms      numeric(14,2) NOT NULL DEFAULT 0,
  total_icms         numeric(14,2) NOT NULL DEFAULT 0,
  total_bc_st        numeric(14,2) NOT NULL DEFAULT 0,
  total_st           numeric(14,2) NOT NULL DEFAULT 0,
  total_ipi          numeric(14,2) NOT NULL DEFAULT 0,
  total_pis          numeric(14,2) NOT NULL DEFAULT 0,
  total_cofins       numeric(14,2) NOT NULL DEFAULT 0,
  total_tributos     numeric(14,2) NOT NULL DEFAULT 0,
  total              numeric(14,2) NOT NULL DEFAULT 0,
  chave              text,
  protocolo          text,
  motivo             text,
  autorizada_em      timestamptz,
  xml                text,
  token              text NOT NULL UNIQUE,
  busca              text NOT NULL DEFAULT '',
  created_by         uuid,
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  deleted_at         timestamptz
);
-- Notas importadas vêm de outro sistema e podem repetir número e série; as demais, não.
CREATE UNIQUE INDEX notas_fiscais_numero_uq ON notas_fiscais (tenant_id, loja_id, modelo, serie, numero) WHERE origem <> 'importada' AND deleted_at IS NULL;
CREATE UNIQUE INDEX notas_fiscais_chave_uq ON notas_fiscais (tenant_id, chave) WHERE chave IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX notas_fiscais_lista_idx ON notas_fiscais (tenant_id, loja_id, modelo, emissao DESC) WHERE deleted_at IS NULL;
CREATE INDEX notas_fiscais_pedido_idx ON notas_fiscais (tenant_id, pedido_id) WHERE pedido_id IS NOT NULL;

CREATE TABLE nota_itens (
  tenant_id    uuid NOT NULL REFERENCES tenants(id),
  nota_id      uuid NOT NULL REFERENCES notas_fiscais(id) ON DELETE CASCADE,
  ordem        int NOT NULL,
  item_id      uuid REFERENCES itens(id) ON DELETE SET NULL,
  codigo       text NOT NULL DEFAULT '',
  ean          text NOT NULL DEFAULT '',
  descricao    text NOT NULL,
  ncm          text NOT NULL DEFAULT '',
  cest         text NOT NULL DEFAULT '',
  cfop         text NOT NULL DEFAULT '',
  unidade      text NOT NULL DEFAULT 'UN',
  quantidade   numeric(14,4) NOT NULL CHECK (quantidade > 0),
  valor_unit   numeric(16,6) NOT NULL DEFAULT 0,
  desconto     numeric(14,2) NOT NULL DEFAULT 0,
  frete        numeric(14,2) NOT NULL DEFAULT 0,
  seguro       numeric(14,2) NOT NULL DEFAULT 0,
  outras       numeric(14,2) NOT NULL DEFAULT 0,
  subtotal     numeric(14,2) NOT NULL DEFAULT 0,
  origem       smallint NOT NULL DEFAULT 0 CHECK (origem BETWEEN 0 AND 8),
  grupo_nome   text NOT NULL DEFAULT '',
  tributos     jsonb NOT NULL DEFAULT '{}',
  PRIMARY KEY (nota_id, ordem)
);
CREATE INDEX ON nota_itens (tenant_id, item_id);

-- Notas de compras: XML de NF-e recebidas de fornecedores, com manifestação do destinatário.
CREATE TABLE notas_compras (
  id                        uuid PRIMARY KEY,
  tenant_id                 uuid NOT NULL REFERENCES tenants(id),
  loja_id                   uuid NOT NULL REFERENCES lojas(id),
  tipo                      text NOT NULL DEFAULT 'nfe' CHECK (tipo IN ('nfe','nfse')),
  chave                     text NOT NULL,
  numero                    text NOT NULL DEFAULT '',
  serie                     text NOT NULL DEFAULT '',
  emissao                   date NOT NULL,
  fornecedor_id             uuid REFERENCES pessoas(id) ON DELETE SET NULL,
  fornecedor_documento      text NOT NULL DEFAULT '',
  fornecedor_nome           text NOT NULL DEFAULT '',
  valor_total               numeric(14,2) NOT NULL DEFAULT 0,
  manifestacao              text CHECK (manifestacao IN ('ciencia','confirmacao','desconhecimento','nao_realizada')),
  manifestacao_justificativa text,
  manifestada_em            timestamptz,
  manifestacao_enviada      boolean NOT NULL DEFAULT false,
  xml                       text NOT NULL,
  busca                     text NOT NULL DEFAULT '',
  created_by                uuid,
  created_at                timestamptz NOT NULL DEFAULT now(),
  deleted_at                timestamptz
);
CREATE UNIQUE INDEX notas_compras_chave_uq ON notas_compras (tenant_id, loja_id, chave) WHERE deleted_at IS NULL;
CREATE INDEX notas_compras_lista_idx ON notas_compras (tenant_id, loja_id, emissao DESC) WHERE deleted_at IS NULL;

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['fiscal_lojas','fiscal_certificados','fiscal_grupos','fiscal_naturezas','notas_fiscais','nota_itens','notas_compras'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- Cadastros fiscais de fábrica de uma empresa (também chamado no cadastro de empresa nova).
-- Os padrões são os do Simples Nacional (CSOSN 102; PIS e COFINS 49 na saída e 98 na entrada); o contador ajusta depois.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_seed_fiscal(t uuid) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
  g record;
  todas uuid[];
  gid uuid;
BEGIN
  INSERT INTO fiscal_lojas (tenant_id, loja_id) SELECT t, id FROM lojas WHERE tenant_id = t ON CONFLICT DO NOTHING;
  IF EXISTS (SELECT 1 FROM fiscal_grupos WHERE tenant_id = t) THEN
    RETURN;
  END IF;
  SELECT coalesce(array_agg(id), '{}') INTO todas FROM lojas WHERE tenant_id = t;
  FOR g IN SELECT * FROM (VALUES
    ('Compra para comercialização', '102', '98'),
    ('Venda de mercadoria', '102', '49'),
    ('Devolução de compra', '102', '49'),
    ('Devolução de venda', '102', '98'),
    ('Venda fora do estado', '102', '49'),
    ('Venda balcão', '102', '49'),
    ('Venda de mercadoria adquirida ou recebida de terceiros', '102', '49'),
    ('Transferência entre lojas', '400', '49')
  ) AS v(nome, icms, pc) LOOP
    INSERT INTO fiscal_grupos (id, tenant_id, nome, regras) VALUES (gen_random_uuid(), t, g.nome, jsonb_build_array(jsonb_build_object(
      'ufs', '[]'::jsonb,
      'icms', jsonb_build_object('situacao', g.icms, 'origem', 0),
      'ipi', jsonb_build_object('situacao', ''),
      'pis', jsonb_build_object('situacao', g.pc),
      'cofins', jsonb_build_object('situacao', g.pc),
      'ibscbs', jsonb_build_object('situacao', '000', 'classificacao', '000001'))));
  END LOOP;
  FOR g IN SELECT * FROM (VALUES
    ('Devolução de compra', '', 'saida', 4, false, 0, 'Devolução de compra', '5202', '6202'),
    ('Venda de mercadoria adquirida ou recebida de terceiros', 'venda', 'saida', 1, false, 0, 'Venda de mercadoria adquirida ou recebida de terceiros', '5102', '6102'),
    ('Venda balcão', 'cupom_fiscal', 'saida', 1, true, 1, 'Venda balcão', '5102', '6108'),
    ('Venda de mercadoria', 'venda_contribuinte', 'saida', 1, false, 0, 'Venda de mercadoria', '5102', '6102'),
    ('Compra para comercialização', 'compra', 'entrada', 1, false, 0, 'Compra para comercialização', '1102', '2102'),
    ('Devolução de venda', '', 'entrada', 4, false, 0, 'Devolução de venda', '1202', '2202'),
    ('Transferência entre lojas', 'transferencia', 'saida', 1, false, 0, 'Transferência entre lojas', '5152', '6152')
  ) AS v(nome, padrao, tipo, fin, cf, atend, grupo, cfi, cfe) LOOP
    SELECT id INTO gid FROM fiscal_grupos WHERE tenant_id = t AND nome = g.grupo;
    INSERT INTO fiscal_naturezas (id, tenant_id, nome, padrao, tipo, finalidade, consumidor_final, atendimento, grupo_id, cfop_interno, cfop_interestadual, lojas)
    VALUES (gen_random_uuid(), t, g.nome, g.padrao, g.tipo, g.fin, g.cf, g.atend, gid, g.cfi, g.cfe, todas);
  END LOOP;
END $$;
-- +goose StatementEnd

SELECT app_seed_fiscal(id) FROM tenants;

SELECT app_fk_tenant();

-- +goose Down
DROP FUNCTION app_seed_fiscal(uuid);
DROP TABLE notas_compras, nota_itens, notas_fiscais, fiscal_naturezas, fiscal_grupos, fiscal_certificados, fiscal_lojas CASCADE;
