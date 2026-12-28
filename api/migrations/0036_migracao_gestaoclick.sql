-- +goose Up
-- Migração de dados do GestãoClick por planilha: cada envio é um lote. Os lotes de saldos e de contas em aberto
-- concluídos não podem ser reimportados (a mesma planilha, para a mesma loja ou tipo de conta, entraria em dobro).
-- A importação grava em blocos (uma transação por bloco); `proxima_linha` é onde recomeçar se um bloco falhar.

CREATE TABLE migracoes (
  id            uuid PRIMARY KEY,
  tenant_id     uuid NOT NULL REFERENCES tenants(id),
  tipo          text NOT NULL CHECK (tipo IN ('pessoas','itens','saldos','contas')),
  arquivo       text NOT NULL,
  chave         text NOT NULL,
  status        text NOT NULL DEFAULT 'mapeamento' CHECK (status IN ('mapeamento','importando','concluida')),
  colunas       text[] NOT NULL DEFAULT '{}',
  mapeamento    jsonb NOT NULL DEFAULT '{}',
  parametros    jsonb NOT NULL DEFAULT '{}',
  linhas        jsonb NOT NULL DEFAULT '[]',
  total         int NOT NULL DEFAULT 0,
  proxima_linha int NOT NULL DEFAULT 0,
  criados       int NOT NULL DEFAULT 0,
  atualizados   int NOT NULL DEFAULT 0,
  qtd_erros     int NOT NULL DEFAULT 0,
  erros         jsonb NOT NULL DEFAULT '[]',
  loja_id       uuid REFERENCES lojas(id),
  created_by    uuid,
  created_at    timestamptz NOT NULL DEFAULT now(),
  concluida_at  timestamptz
);
CREATE UNIQUE INDEX migracoes_lote_uq ON migracoes (tenant_id, tipo, chave) WHERE status = 'concluida' AND tipo IN ('saldos','contas');
CREATE INDEX ON migracoes (tenant_id, created_at DESC);

-- A migração procura a pessoa pelo nome (sem documento) a cada linha: sem o índice, 10.000 linhas varrem a tabela 10.000 vezes.
CREATE INDEX pessoas_nome_idx ON pessoas (tenant_id, papel, lower(nome)) WHERE deleted_at IS NULL;

ALTER TABLE migracoes ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON migracoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

ALTER TABLE estoque_movimentos DROP CONSTRAINT estoque_movimentos_origem_check;
ALTER TABLE estoque_movimentos ADD CONSTRAINT estoque_movimentos_origem_check
  CHECK (origem IN ('saldo_inicial','cadastro','ajuste','zerar','transferencia','compra','estorno_compra','venda','estorno_venda','os','estorno_os','devolucao','migracao'));

SELECT app_fk_tenant();

-- +goose Down
DROP INDEX pessoas_nome_idx;
DELETE FROM estoque_movimentos WHERE origem = 'migracao';
ALTER TABLE estoque_movimentos DROP CONSTRAINT estoque_movimentos_origem_check;
ALTER TABLE estoque_movimentos ADD CONSTRAINT estoque_movimentos_origem_check
  CHECK (origem IN ('saldo_inicial','cadastro','ajuste','zerar','transferencia','compra','estorno_compra','venda','estorno_venda','os','estorno_os','devolucao'));
DROP TABLE migracoes;
