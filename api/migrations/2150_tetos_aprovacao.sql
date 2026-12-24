-- +goose Up
SET LOCAL lock_timeout = '10s';

-- tetos-57 (L8): liberação remota dos tetos acumulados (pagamentos no dia e compras no mês) pela mesma alçada. O pedido de aprovação
-- que libera um teto guarda qual teto, o dia ou o mês em que vale e quando foi usado: uma aprovação, uma operação, no período dela.
ALTER TABLE aprovacoes ADD COLUMN teto_chave text, ADD COLUMN teto_periodo date, ADD COLUMN teto_fim timestamptz,
  ADD COLUMN teto_usada_em timestamptz;

-- A compra criada quando alguém aprova o pedido de um agente fica com created_by de quem aprovou; o comprador, para o teto do mês no
-- recebimento, é quem pediu. Vazio (o padrão, e todas as compras de hoje) = quem criou.
ALTER TABLE compras ADD COLUMN comprador_id uuid REFERENCES users(id);
SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE compras DROP COLUMN comprador_id;
ALTER TABLE aprovacoes DROP COLUMN teto_chave, DROP COLUMN teto_periodo, DROP COLUMN teto_fim, DROP COLUMN teto_usada_em;
