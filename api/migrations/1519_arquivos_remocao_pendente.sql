-- CAD-02 (revisão): arquivos de dados pessoais (anexos, foto de visita, anexo de mensagem) que a anonimização precisa apagar do
-- armazenamento. A chave entra aqui na mesma transação da anonimização; se a remoção falhar depois do commit, a varredura diária
-- (eventos/tempo) tenta de novo até conseguir.
-- +goose Up
CREATE TABLE arquivos_remocao_pendente (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  storage_key text NOT NULL,
  origem      text NOT NULL DEFAULT '',
  tentativas  integer NOT NULL DEFAULT 0,
  erro        text NOT NULL DEFAULT '',
  criado_em   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, storage_key)
);
ALTER TABLE arquivos_remocao_pendente ENABLE ROW LEVEL SECURITY;
ALTER TABLE arquivos_remocao_pendente FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON arquivos_remocao_pendente USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE arquivos_remocao_pendente;
