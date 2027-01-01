-- +goose Up
-- Primeiro acesso (E-04): o assistente de boas-vindas só abre para o dono de uma empresa criada por "Criar conta".
-- Empresas que já existem ficam com primeiro_acesso_user_id nulo e não veem nada. Fica "pendente" enquanto houver dono
-- e primeiro_acesso_em for nulo; concluir ou "Fazer depois" grava a data e a ação, e o assistente nunca reabre sozinho.
ALTER TABLE tenants
  ADD COLUMN primeiro_acesso_user_id uuid,
  ADD COLUMN primeiro_acesso_em timestamptz,
  ADD COLUMN primeiro_acesso_acao text CHECK (primeiro_acesso_acao IN ('concluir','dispensar'));

-- O link de redefinição de senha também serve de convite: o convidado ainda não tem senha e o link vale mais tempo.
ALTER TABLE senha_redefinicoes ADD COLUMN convite boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE senha_redefinicoes DROP COLUMN convite;
ALTER TABLE tenants DROP COLUMN primeiro_acesso_acao, DROP COLUMN primeiro_acesso_em, DROP COLUMN primeiro_acesso_user_id;
