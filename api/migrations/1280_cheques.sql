-- CHQ-01: cheques recebidos (pré-datados). O cheque é um papel na carteira da loja, ligado à parcela a receber: «em_carteira» até o
-- depósito, «depositado», «compensado» (a baixa da parcela sai neste momento, pelo caminho de sempre do Financeiro, e fica em baixa_id),
-- «devolvido» (a baixa é estornada, a parcela reabre e a baixa antiga continua na trilha) ou «repassado» (paga uma conta a pagar de
-- fornecedor: repasse_baixa_id é a baixa dessa conta e baixa_id, a da parcela; as duas baixas ficam sem conta bancária). O cheque devolvido
-- pode voltar à carteira (reapresentação). O mesmo cheque (banco, agência, conta e número) só entra uma vez.
-- +goose Up
CREATE TABLE cheques (
  id                        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id                 uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id                   uuid NOT NULL REFERENCES lojas(id),
  cliente_id                uuid NOT NULL REFERENCES pessoas(id),
  lancamento_id             uuid NOT NULL REFERENCES lancamentos(id),
  numero                    text NOT NULL CHECK (length(numero) BETWEEN 1 AND 20),
  banco                     text NOT NULL CHECK (length(banco) BETWEEN 1 AND 60),
  agencia                   text NOT NULL DEFAULT '' CHECK (length(agencia) <= 20),
  conta                     text NOT NULL DEFAULT '' CHECK (length(conta) <= 30),
  emitente                  text NOT NULL CHECK (length(emitente) BETWEEN 1 AND 120),
  valor                     numeric(14,2) NOT NULL CHECK (valor > 0),
  bom_para                  date NOT NULL,
  status                    text NOT NULL DEFAULT 'em_carteira' CHECK (status IN ('em_carteira', 'depositado', 'compensado', 'devolvido', 'repassado')),
  conta_financeira_id       uuid REFERENCES contas_bancarias(id),
  baixa_id                  uuid REFERENCES lancamento_baixas(id),
  devolvido_motivo          text NOT NULL DEFAULT '' CHECK (length(devolvido_motivo) <= 300),
  devolucoes                smallint NOT NULL DEFAULT 0, -- quantas vezes voltou (a reapresentação só vale depois da primeira)
  repassado_lancamento_id   uuid REFERENCES lancamentos(id),
  repasse_baixa_id          uuid REFERENCES lancamento_baixas(id),
  depositado_em             date,
  compensado_em             date,
  devolvido_em              date,
  repassado_em              date,
  created_by                uuid,
  created_at                timestamptz NOT NULL DEFAULT now(),
  updated_at                timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, banco, agencia, conta, numero)
);
CREATE INDEX cheques_carteira ON cheques (tenant_id, status, bom_para);
CREATE INDEX cheques_lancamento ON cheques (tenant_id, lancamento_id);
CREATE INDEX cheques_cliente ON cheques (tenant_id, cliente_id);
ALTER TABLE cheques ENABLE ROW LEVEL SECURITY;
ALTER TABLE cheques FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON cheques USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE cheques;
