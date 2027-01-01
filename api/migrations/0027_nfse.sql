-- +goose Up
-- Etapa 5 (X-07): NFS-e pelo padrão nacional. Configuração por loja, atividades de serviço e as notas de serviço.
-- A emissão passa pelo fiscal.EmissorNFSe (internal/fiscal/nfse); o certificado A1 é o de fiscal_certificados.

-- Emissão de NFS-e de cada loja. A inscrição municipal, o CNAE e o código IBGE do município continuam em fiscal_lojas.
-- layout é fixo em 'nacional' (decisão do Rafael: sem integradora).
CREATE TABLE nfse_lojas (
  tenant_id        uuid NOT NULL REFERENCES tenants(id),
  loja_id          uuid PRIMARY KEY REFERENCES lojas(id) ON DELETE CASCADE,
  layout           text NOT NULL DEFAULT 'nacional' CHECK (layout = 'nacional'),
  ambiente         smallint NOT NULL DEFAULT 2 CHECK (ambiente IN (1,2)),
  serie            int NOT NULL DEFAULT 1 CHECK (serie BETWEEN 1 AND 89999),
  ultimo           bigint NOT NULL DEFAULT 0 CHECK (ultimo >= 0),
  regime           text NOT NULL DEFAULT 'sn' CHECK (regime IN ('sn','sn_excesso','normal','mei')),
  regime_especial  smallint NOT NULL DEFAULT 0 CHECK (regime_especial IN (0,1,2,3,4,5,6,9)),
  apuracao         smallint NOT NULL DEFAULT 1 CHECK (apuracao BETWEEN 0 AND 3),
  natureza         text NOT NULL DEFAULT 'tributacao_municipio',
  info_complementar text NOT NULL DEFAULT '',
  updated_at       timestamptz NOT NULL DEFAULT now()
);

-- Atividades de serviço: código de tributação nacional, NBS, CNAE e alíquota de ISS que o formulário da nota preenche.
CREATE TABLE nfse_atividades (
  id                  uuid PRIMARY KEY,
  tenant_id           uuid NOT NULL REFERENCES tenants(id),
  nome                text NOT NULL,
  codigo_tributacao   text NOT NULL DEFAULT '',
  codigo_municipal    text NOT NULL DEFAULT '',
  nbs                 text NOT NULL DEFAULT '',
  cnae                text NOT NULL DEFAULT '',
  descricao           text NOT NULL DEFAULT '',
  aliquota_iss        numeric(5,2) NOT NULL DEFAULT 0 CHECK (aliquota_iss BETWEEN 0 AND 100),
  ativa               boolean NOT NULL DEFAULT true,
  created_by          uuid,
  created_at          timestamptz NOT NULL DEFAULT now(),
  updated_at          timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);

-- Nota de serviço. numero é o nDPS (o "RPS" da referência); o número da NFS-e vem da Sefin (numero_nfse).
-- status: aberta (rascunho), enviando, aprovada, reprovada, cancelada, denegada.
CREATE TABLE notas_servico (
  id                   uuid PRIMARY KEY,
  tenant_id            uuid NOT NULL REFERENCES tenants(id),
  loja_id              uuid NOT NULL REFERENCES lojas(id),
  serie                int NOT NULL DEFAULT 1,
  numero               bigint NOT NULL CHECK (numero > 0),
  origem               text NOT NULL DEFAULT 'manual' CHECK (origem IN ('manual','venda')),
  pedido_id            uuid REFERENCES pedidos(id) ON DELETE SET NULL,
  status               text NOT NULL DEFAULT 'aberta' CHECK (status IN ('aberta','enviando','aprovada','reprovada','cancelada','denegada')),
  ambiente             smallint NOT NULL DEFAULT 2 CHECK (ambiente IN (1,2)),
  natureza             text NOT NULL DEFAULT 'tributacao_municipio',
  emissao              timestamptz NOT NULL DEFAULT now(),
  competencia          date NOT NULL DEFAULT current_date,
  municipio_incidencia text NOT NULL DEFAULT '',
  municipio_incidencia_nome text NOT NULL DEFAULT '',
  local_prestacao      boolean NOT NULL DEFAULT false,
  municipio_prestacao  text NOT NULL DEFAULT '',
  tomador_id           uuid REFERENCES pessoas(id) ON DELETE SET NULL,
  tomador              jsonb,
  atividade_id         uuid REFERENCES nfse_atividades(id) ON DELETE SET NULL,
  descricao            text NOT NULL DEFAULT '',
  codigo_tributacao    text NOT NULL DEFAULT '',
  codigo_municipal     text NOT NULL DEFAULT '',
  nbs                  text NOT NULL DEFAULT '',
  cnae                 text NOT NULL DEFAULT '',
  atividade_descricao  text NOT NULL DEFAULT '',
  tipo_imunidade       smallint,
  tipo_suspensao       smallint,
  processo_suspensao   text NOT NULL DEFAULT '',
  valor_servicos       numeric(14,2) NOT NULL DEFAULT 0,
  deducoes             numeric(14,2) NOT NULL DEFAULT 0,
  descontos            numeric(14,2) NOT NULL DEFAULT 0,
  base_calculo         numeric(14,2) NOT NULL DEFAULT 0,
  aliquota_iss         numeric(5,2) NOT NULL DEFAULT 0,
  valor_iss            numeric(14,2) NOT NULL DEFAULT 0,
  iss_retido           boolean NOT NULL DEFAULT false,
  impostos             jsonb NOT NULL DEFAULT '{}',
  descontar_impostos   boolean NOT NULL DEFAULT true,
  total_retido         numeric(14,2) NOT NULL DEFAULT 0,
  total_liquido        numeric(14,2) NOT NULL DEFAULT 0,
  informacoes          text NOT NULL DEFAULT '',
  id_dps               text,
  chave                text,
  numero_nfse          text,
  codigo_verificacao   text,
  autorizada_em        timestamptz,
  cancelada_em         timestamptz,
  motivo               text,
  motivo_cancelamento  text,
  xml_dps              text,
  xml                  text,
  xml_evento           text,
  simulada             boolean NOT NULL DEFAULT false,
  token                text NOT NULL UNIQUE,
  busca                text NOT NULL DEFAULT '',
  created_by           uuid,
  created_at           timestamptz NOT NULL DEFAULT now(),
  updated_at           timestamptz NOT NULL DEFAULT now(),
  deleted_at           timestamptz
);
-- O nDPS é único por loja, série e ambiente, mesmo depois de a nota ser excluída da lista (a Sefin guarda o IdDPS).
CREATE UNIQUE INDEX notas_servico_numero_uq ON notas_servico (tenant_id, loja_id, ambiente, serie, numero);
CREATE UNIQUE INDEX notas_servico_chave_uq ON notas_servico (tenant_id, chave) WHERE chave IS NOT NULL;
CREATE UNIQUE INDEX notas_servico_pedido_ativa_uq ON notas_servico (tenant_id, pedido_id)
  WHERE pedido_id IS NOT NULL AND deleted_at IS NULL AND status NOT IN ('cancelada','reprovada','denegada');
CREATE INDEX notas_servico_lista_idx ON notas_servico (tenant_id, loja_id, emissao DESC) WHERE deleted_at IS NULL;

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['nfse_lojas','nfse_atividades','notas_servico'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- Lojas que já existem ganham a configuração de NFS-e a partir do regime fiscal que já tinham.
INSERT INTO nfse_lojas (tenant_id, loja_id, regime)
SELECT l.tenant_id, l.id, CASE f.crt WHEN 2 THEN 'sn_excesso' WHEN 3 THEN 'normal' ELSE 'sn' END
FROM lojas l LEFT JOIN fiscal_lojas f ON f.loja_id = l.id
ON CONFLICT DO NOTHING;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE notas_servico, nfse_atividades, nfse_lojas CASCADE;
