-- NOT-04: entrega por e-mail dos avisos do sino, por pessoa. Padrão «nunca»: nenhum e-mail novo sai sem a pessoa ligar.
--   notificacao_preferencias.email   nunca | na_hora | resumo (por tipo de aviso)
--   notificacoes.email_pendente      aviso «na hora» gravado na transação do fato; o job o envia depois do commit (caixa de saída)
--   usuario_notificacao_envios       resumo diário já enviado por pessoa e dia: a chave que impede o reenvio após reinício

-- +goose Up
ALTER TABLE notificacao_preferencias ADD COLUMN email text NOT NULL DEFAULT 'nunca' CHECK (email IN ('nunca', 'na_hora', 'resumo'));

ALTER TABLE notificacoes
  ADD COLUMN email_pendente  boolean     NOT NULL DEFAULT false,
  ADD COLUMN email_enviado_em timestamptz,
  ADD COLUMN email_tentativas smallint    NOT NULL DEFAULT 0;
CREATE INDEX notificacoes_email_pendente_idx ON notificacoes (tenant_id) WHERE email_pendente;

CREATE TABLE usuario_notificacao_envios (
  tenant_id   uuid        NOT NULL REFERENCES tenants(id),
  user_id     uuid        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  tipo        text        NOT NULL CHECK (tipo IN ('resumo')),
  dia         date        NOT NULL,
  avisos      int         NOT NULL DEFAULT 0,
  pendente    boolean     NOT NULL DEFAULT false, -- o envio falhou: nova tentativa em proxima_em, até 3 por dia
  tentativas  int         NOT NULL DEFAULT 0,
  proxima_em  timestamptz,
  enviado_em  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, tipo, dia)
);
CREATE INDEX usuario_notificacao_envios_dia_idx ON usuario_notificacao_envios (dia);

ALTER TABLE usuario_notificacao_envios ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON usuario_notificacao_envios USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON usuario_notificacao_envios TO nitrous_app;
-- Retenção (nitrous_sys, entre empresas): só lê a data e apaga os registros com mais de 90 dias.
GRANT SELECT (dia), DELETE ON usuario_notificacao_envios TO nitrous_sys;
CREATE POLICY sys_ler ON usuario_notificacao_envios FOR SELECT TO nitrous_sys USING (dia < current_date - 90);
CREATE POLICY sys_expurgar ON usuario_notificacao_envios FOR DELETE TO nitrous_sys USING (dia < current_date - 90);

-- Descoberta entre empresas (nitrous_sys): só quais empresas têm resumo ligado ou aviso «na hora» por enviar; o texto é lido depois, sob RLS.
GRANT SELECT (tenant_id, email) ON notificacao_preferencias TO nitrous_sys;
CREATE POLICY sys_ler_email ON notificacao_preferencias FOR SELECT TO nitrous_sys USING (email = 'resumo');
GRANT SELECT (tenant_id, email_pendente) ON notificacoes TO nitrous_sys;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE usuario_notificacao_envios;
DROP INDEX notificacoes_email_pendente_idx;
ALTER TABLE notificacoes DROP COLUMN email_pendente, DROP COLUMN email_enviado_em, DROP COLUMN email_tentativas;
DROP POLICY sys_ler_email ON notificacao_preferencias;
ALTER TABLE notificacao_preferencias DROP COLUMN email;
