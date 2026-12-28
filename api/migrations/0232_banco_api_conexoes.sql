-- +goose Up
-- F-20: integração bancária por API (Banco Inter primeiro; Itaú e C6 entram na mesma base). Uma conexão por conta bancária.
-- Credenciais (client_id, client_secret, certificado e chave privada) ficam CIFRADAS (AES-256-GCM, subchave HKDF própria, dado
-- autenticado com empresa e conta) e nunca saem da API: o que a tela vê é só impressão digital, validade e os últimos 4 do client_id.
CREATE TABLE banco_api_conexoes (
  id                    uuid PRIMARY KEY,
  tenant_id             uuid NOT NULL REFERENCES tenants(id),
  conta_bancaria_id     uuid NOT NULL REFERENCES contas_bancarias(id),
  banco                 text NOT NULL CHECK (banco ~ '^[0-9]{3}$'),
  ambiente              text NOT NULL CHECK (ambiente IN ('sandbox','producao')),
  ativo                 boolean NOT NULL DEFAULT true,
  usa_cobranca          boolean NOT NULL DEFAULT true,
  usa_pix               boolean NOT NULL DEFAULT true,
  usa_extrato           boolean NOT NULL DEFAULT true,
  conta_corrente        text NOT NULL DEFAULT '',
  client_id_cifrado     bytea NOT NULL,
  client_secret_cifrado bytea NOT NULL,
  certificado_cifrado   bytea NOT NULL,
  chave_cifrada         bytea NOT NULL,
  client_id_final       text NOT NULL DEFAULT '',
  cert_assunto          text NOT NULL DEFAULT '',
  cert_fingerprint      text NOT NULL DEFAULT '',
  cert_validade         timestamptz,
  webhook_rotacao       int NOT NULL DEFAULT 1,
  webhook_registrado_em timestamptz,
  webhook_erro          text NOT NULL DEFAULT '',
  teste_em              timestamptz,
  teste_ok              boolean,
  teste_erro            text NOT NULL DEFAULT '',
  extrato_ate           date,
  extrato_sync_em       timestamptz,
  extrato_erro          text NOT NULL DEFAULT '',
  cobranca_sync_em      timestamptz,
  created_by            uuid,
  created_at            timestamptz NOT NULL DEFAULT now(),
  updated_at            timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, conta_bancaria_id)
);

ALTER TABLE banco_api_conexoes ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON banco_api_conexoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON banco_api_conexoes TO nitrous_app;
-- As rotinas de fundo (extrato diário e consulta de boletos) não têm empresa de partida: o papel nitrous_sys só descobre quais
-- empresas têm conexão ativa. Todo o resto é lido depois, sob RLS, no contexto da empresa.
GRANT SELECT (tenant_id, ativo) ON banco_api_conexoes TO nitrous_sys;
CREATE POLICY sys_listar ON banco_api_conexoes FOR SELECT TO nitrous_sys USING (ativo);

-- Boleto emitido pela API: o banco devolve código de solicitação, nosso número, linha digitável e o Pix copia e cola.
ALTER TABLE boleto_configuracoes DROP CONSTRAINT boleto_configuracoes_formato_check;
ALTER TABLE boleto_configuracoes ADD CONSTRAINT boleto_configuracoes_formato_check CHECK (formato IN ('cnab240','cnab400','api'));
ALTER TABLE boletos
  ADD COLUMN canal text NOT NULL DEFAULT 'cnab' CHECK (canal IN ('cnab','api')),
  ADD COLUMN api_codigo text,
  ADD COLUMN api_txid text NOT NULL DEFAULT '',
  ADD COLUMN api_pix_copia_cola text NOT NULL DEFAULT '',
  ADD COLUMN api_consultado_em timestamptz;
CREATE UNIQUE INDEX boletos_api_codigo_uq ON boletos (tenant_id, api_codigo) WHERE api_codigo IS NOT NULL;
CREATE INDEX boletos_api_abertos_idx ON boletos (tenant_id, conta_bancaria_id) WHERE canal = 'api' AND situacao IN ('nao_enviado','enviado','protestado');

-- Extrato que chega pela API entra na mesma conciliação do OFX.
ALTER TABLE extratos DROP CONSTRAINT extratos_formato_check;
ALTER TABLE extratos ADD CONSTRAINT extratos_formato_check CHECK (formato IN ('sgml','xml','api'));

SELECT app_fk_tenant();

-- +goose Down
DROP INDEX boletos_api_abertos_idx, boletos_api_codigo_uq;
ALTER TABLE boletos DROP COLUMN canal, DROP COLUMN api_codigo, DROP COLUMN api_txid, DROP COLUMN api_pix_copia_cola, DROP COLUMN api_consultado_em;
DROP TABLE banco_api_conexoes;
