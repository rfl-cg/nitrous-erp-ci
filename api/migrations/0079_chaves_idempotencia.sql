-- +goose Up
-- W-04: Idempotency-Key. Quem cria pedido, venda ou compra pela API (ou pelo MCP) manda uma chave; repetir a chamada
-- devolve a resposta original. O bloqueio e a gravação da resposta fazem parte da transação do documento.
-- Guarda 24 h; o expurgo (platform/idempotencia) apaga as vencidas, entre empresas, como nitrous_sys.
CREATE TABLE chaves_idempotencia (
  id           uuid PRIMARY KEY,
  tenant_id    uuid NOT NULL REFERENCES tenants(id),
  usuario_id   uuid NOT NULL,                                  -- ator (usuário, chave de API ou OAuth); a chave vale por ator
  loja_id      uuid NOT NULL REFERENCES lojas(id),
  chave        text NOT NULL CHECK (char_length(chave) BETWEEN 1 AND 64),
  rota         text NOT NULL,                                  -- operação (ex.: criar-orcamento)
  hash_corpo   text NOT NULL,                                  -- SHA-256 do corpo em JSON canônico
  resposta     bytea NOT NULL,
  criada_em    timestamptz NOT NULL DEFAULT statement_timestamp(),
  expira_em    timestamptz NOT NULL DEFAULT statement_timestamp() + interval '24 hours'
);
CREATE UNIQUE INDEX chaves_idempotencia_unica ON chaves_idempotencia (tenant_id, usuario_id, loja_id, rota, chave);
CREATE INDEX chaves_idempotencia_expurgo ON chaves_idempotencia (expira_em);

ALTER TABLE chaves_idempotencia ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON chaves_idempotencia USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());


-- Expurgo (entre empresas, em lotes): só enxerga e apaga o que já venceu.
GRANT SELECT (id, expira_em), DELETE ON chaves_idempotencia TO nitrous_sys;
CREATE POLICY sys_ler ON chaves_idempotencia FOR SELECT TO nitrous_sys USING (expira_em < now());
CREATE POLICY sys_expurgar ON chaves_idempotencia FOR DELETE TO nitrous_sys USING (expira_em < now());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE chaves_idempotencia;
