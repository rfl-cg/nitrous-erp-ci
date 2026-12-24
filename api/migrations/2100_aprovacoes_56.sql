-- +goose Up
SET LOCAL lock_timeout = '10s';

-- aprovacoes-56. Q14: o limite que barrou a execução de um pedido do agente, para quem pode liberar no mesmo clique.
-- Q11: valor por item abaixo do qual a alçada aceita aprovação em lote; vazio (o padrão) = lote indisponível.
-- A liberação nasce desligada: só o administrador liga (mcp_config.liberar_limite).
ALTER TABLE mcp_aprovacoes ADD COLUMN limite_barrado jsonb;
ALTER TABLE mcp_config ADD COLUMN liberar_limite boolean NOT NULL DEFAULT false;
ALTER TABLE acesso_config ADD COLUMN aprovar_lote_abaixo numeric(14,2) CHECK (aprovar_lote_abaixo > 0);

-- +goose Down
ALTER TABLE acesso_config DROP COLUMN aprovar_lote_abaixo;
ALTER TABLE mcp_config DROP COLUMN liberar_limite;
ALTER TABLE mcp_aprovacoes DROP COLUMN limite_barrado;
