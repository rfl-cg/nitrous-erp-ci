-- +goose Up
-- YT-05, revisão: o link do e-mail ganha versão (um reenvio gera um link novo e revoga os anteriores; link_versao_reservada dá a
-- cada tentativa de envio uma versão única, e link_versao só avança quando o envio deu certo). A rotina horária enxerga, entre
-- empresas, só quais têm pacote para limpar: vencido (mais de 12 meses) ou preso em «gerando» há mais de uma hora. A limpeza em si
-- roda sob RLS, empresa por empresa.
ALTER TABLE pacotes_contador ADD COLUMN link_versao integer NOT NULL DEFAULT 0, ADD COLUMN link_versao_reservada integer NOT NULL DEFAULT 0;

GRANT SELECT (tenant_id, created_at, status) ON pacotes_contador TO nitrous_sys;
CREATE POLICY sys_limpar ON pacotes_contador FOR SELECT TO nitrous_sys
  USING (created_at < now() - interval '12 months' OR (status = 'gerando' AND created_at < now() - interval '1 hour'));

-- +goose Down
DROP POLICY sys_limpar ON pacotes_contador;
REVOKE SELECT (tenant_id, created_at, status) ON pacotes_contador FROM nitrous_sys;
ALTER TABLE pacotes_contador DROP COLUMN link_versao_reservada, DROP COLUMN link_versao;
