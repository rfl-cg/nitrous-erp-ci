-- MP-04: maquininha Point do Mercado Pago (API Orders). Cada linha é uma cobrança que uma pessoa mandou para um terminal, a partir
-- de uma conta a receber. A venda aprovada vira uma venda de cartão (cartao_transacoes, adquirente «mercadopago_point») ligada à
-- conta, e a baixa acontece na conciliação de cartões (CON-01). Desligado por padrão: só com «point_ativo» na conexão.
-- Nenhum dado de cartão é guardado. Plano: docs/modulos/integracoes.md §4.
-- +goose Up
CREATE TABLE mp_point_cobrancas (
  id               uuid PRIMARY KEY,
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id          uuid NOT NULL REFERENCES lojas(id),
  conexao_id       uuid NOT NULL REFERENCES integracoes_conexoes(id),
  lancamento_id    uuid NOT NULL REFERENCES lancamentos(id),
  -- a intenção de quem clicou: repetir o pedido (resposta perdida) não cobra de novo
  chave            uuid NOT NULL,
  terminal_id      text NOT NULL,
  valor            numeric(14,2) NOT NULL CHECK (valor > 0),
  descricao        text NOT NULL DEFAULT '',
  situacao         text NOT NULL DEFAULT 'criando' CHECK (situacao IN ('criando', 'aberta', 'paga', 'conferencia', 'falhou', 'cancelada', 'expirada', 'estornada')),
  order_id         text NOT NULL DEFAULT '',
  pagamento_id     text NOT NULL DEFAULT '',
  metodo           text NOT NULL DEFAULT '',
  parcelas         int NOT NULL DEFAULT 1 CHECK (parcelas >= 1),
  mensagem         text NOT NULL DEFAULT '',
  -- por que está em «conferencia»: só «sem_confirmacao» (não se sabe se a cobrança chegou) aceita a resposta do provedor depois
  motivo_revisao   text NOT NULL DEFAULT '' CHECK (motivo_revisao IN ('', 'sem_confirmacao', 'divergencia', 'devolucao', 'liberacao')),
  descartada_em    timestamptz,
  descartada_por   uuid,
  -- um envio em voo por cobrança: quem reserva envia; a reserva vence sozinha
  envio_token      uuid,
  envio_ate        timestamptz,
  tentativas       int NOT NULL DEFAULT 0,
  transacao_id     uuid REFERENCES cartao_transacoes(id) ON DELETE SET NULL,
  liberado_em      date,
  paga_em          timestamptz,
  created_by       uuid,
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, chave)
);
-- no máximo uma cobrança viva por conta a receber
CREATE UNIQUE INDEX mp_point_viva_uq ON mp_point_cobrancas (tenant_id, lancamento_id) WHERE situacao IN ('criando', 'aberta', 'paga');
CREATE UNIQUE INDEX mp_point_ordem_uq ON mp_point_cobrancas (tenant_id, order_id) WHERE order_id <> '';
CREATE INDEX mp_point_lanc ON mp_point_cobrancas (tenant_id, lancamento_id, created_at DESC);
-- as outras FKs compostas: a tabela cresce a cada cobrança e estas linhas são lidas ao mexer na conexão, na loja e na venda de cartão
CREATE INDEX mp_point_conexao ON mp_point_cobrancas (tenant_id, conexao_id);
CREATE INDEX mp_point_loja ON mp_point_cobrancas (tenant_id, loja_id);
CREATE INDEX mp_point_transacao ON mp_point_cobrancas (tenant_id, transacao_id) WHERE transacao_id IS NOT NULL;
ALTER TABLE mp_point_cobrancas ENABLE ROW LEVEL SECURITY;
ALTER TABLE mp_point_cobrancas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mp_point_cobrancas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON mp_point_cobrancas TO nitrous_app;

-- O aviso de ordem chega a um endereço único da aplicação (sem a empresa no caminho). Depois de conferir a assinatura, o papel de
-- sistema descobre só a empresa e a conexão pela ordem (ou pela referência da cobrança).
-- +goose StatementBegin
CREATE FUNCTION app_mp_point_destino(p_ordem text, p_ref uuid) RETURNS TABLE (o_tenant uuid, o_conexao uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT tenant_id, conexao_id FROM mp_point_cobrancas WHERE (p_ordem <> '' AND order_id = p_ordem) OR id = p_ref ORDER BY (order_id = p_ordem) DESC LIMIT 1
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_mp_point_destino(text, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_mp_point_destino(text, uuid) TO nitrous_sys;

-- +goose StatementBegin
-- A rotina também visita a empresa cuja conexão caiu enquanto havia cobrança sem desfecho (para levá-la à conferência).
CREATE OR REPLACE FUNCTION app_mp_empresas() RETURNS TABLE (o_tenant uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT tenant_id FROM integracoes_conexoes WHERE provedor = 'mp' AND estado IN ('conectada', 'erro')
  UNION SELECT tenant_id FROM mp_point_cobrancas WHERE situacao IN ('criando', 'aberta') OR situacao = 'paga' AND liberado_em IS NULL
$$;
-- +goose StatementEnd

-- +goose StatementBegin

-- Aviso sem external_reference de uma ordem que ainda não foi gravada: havendo envio recente nessa conta do Mercado Pago, o
-- endereço pede que o aviso seja repetido (devolve só verdadeiro ou falso).
CREATE FUNCTION app_mp_point_enviando(p_conta text) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT EXISTS (SELECT 1 FROM mp_point_cobrancas p JOIN integracoes_conexoes c ON c.id = p.conexao_id
    WHERE c.provedor = 'mp' AND c.ext_conta_id = p_conta AND p.order_id = '' AND p.situacao IN ('criando', 'conferencia')
      AND p.created_at > now() - interval '30 minutes')
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_mp_point_enviando(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_mp_point_enviando(text) TO nitrous_sys;

-- o dinheiro de um link que não vai virar baixa: a pessoa registra o destino (não movimenta nada)
ALTER TABLE mp_pagamentos ADD COLUMN resolvido_em timestamptz, ADD COLUMN resolvido_por uuid, ADD COLUMN resolvido_motivo text NOT NULL DEFAULT '';

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE mp_pagamentos DROP COLUMN resolvido_em, DROP COLUMN resolvido_por, DROP COLUMN resolvido_motivo;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_mp_empresas() RETURNS TABLE (o_tenant uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT DISTINCT tenant_id FROM integracoes_conexoes WHERE provedor = 'mp' AND estado IN ('conectada', 'erro')
$$;
-- +goose StatementEnd
DROP FUNCTION app_mp_point_enviando(text);
DROP FUNCTION app_mp_point_destino(text, uuid);
DROP TABLE mp_point_cobrancas;
