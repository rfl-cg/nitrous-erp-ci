-- +goose Up
-- FIS-04: alerta ativo da consulta agendada das notas de compras e ciência automática. A loja guarda quantas rodadas seguidas falharam,
-- quando o sino já avisou da falha (vazio = sem aviso aberto) e se a rodada manifesta sozinha a «ciência da operação» (desligada por padrão).
-- Só colunas novas em tabela que já tem RLS (tenant_isolation): sem tabela nova.
ALTER TABLE fiscal_lojas
  ADD COLUMN consulta_auto_falhas int NOT NULL DEFAULT 0,
  ADD COLUMN consulta_auto_avisada_em timestamptz,
  ADD COLUMN ciencia_automatica boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE fiscal_lojas DROP COLUMN consulta_auto_falhas, DROP COLUMN consulta_auto_avisada_em, DROP COLUMN ciencia_automatica;
