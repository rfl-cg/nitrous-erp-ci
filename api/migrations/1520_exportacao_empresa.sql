-- +goose Up
-- EXP-01: exportar todos os dados da empresa (portabilidade e garantia de saída). Cada pedido gera um ZIP (um CSV por assunto, os XML das
-- notas, os anexos e o LEIAME) que fica guardado por 7 dias e só é baixado por quem administra a empresa, logado.

CREATE TABLE exportacoes_empresa (
  id               uuid PRIMARY KEY,
  tenant_id        uuid NOT NULL REFERENCES tenants(id),
  solicitante_id   uuid NOT NULL REFERENCES users(id),
  solicitante_nome text NOT NULL DEFAULT '',
  status           text NOT NULL DEFAULT 'gerando' CHECK (status IN ('gerando', 'pronta', 'falhou', 'expirada')),
  erro             text NOT NULL DEFAULT '',
  progresso        integer NOT NULL DEFAULT 0,      -- arquivos já gravados no ZIP
  qtd_arquivos     integer NOT NULL DEFAULT 0,
  bytes            bigint NOT NULL DEFAULT 0,
  sha256           text NOT NULL DEFAULT '',        -- impressão do ZIP, para quem baixa conferir
  nome_arquivo     text NOT NULL DEFAULT '',
  arquivo          text NOT NULL DEFAULT '',        -- chave no armazenamento; vazio = arquivo já apagado
  iniciado_em      timestamptz,                     -- vazio = ainda na fila (nenhuma montagem começou); a limpeza só dá como morto o que começou
  download_nonce   uuid,                            -- link de download de uso único (vale poucos minutos): some depois de usado
  download_ate     timestamptz,
  expira_em        timestamptz,                     -- até quando o ZIP pode ser baixado (7 dias depois de pronto)
  baixado_em       timestamptz,
  email_status     text NOT NULL DEFAULT '' CHECK (email_status IN ('', 'enviado', 'falhou', 'sem_servidor')),
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX exportacoes_empresa_lista_idx ON exportacoes_empresa (tenant_id, created_at DESC);
CREATE INDEX exportacoes_empresa_solicitante_idx ON exportacoes_empresa (tenant_id, solicitante_id); -- serve à FK composta (tenant_id, solicitante_id)

ALTER TABLE exportacoes_empresa ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON exportacoes_empresa USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON exportacoes_empresa TO nitrous_app;

-- A rotina que apaga os ZIP vencidos não tem empresa de partida: o papel nitrous_sys só descobre quais empresas têm exportação a
-- limpar (vencida, ou que ficou «gerando» e morreu) e quanto o armazenamento guarda no total (o teto global de ZIP). Ler e apagar o
-- arquivo é depois, sob RLS, no contexto de cada empresa.
GRANT SELECT (tenant_id, status, expira_em, created_at, iniciado_em, arquivo, bytes) ON exportacoes_empresa TO nitrous_sys;
CREATE POLICY sys_limpar ON exportacoes_empresa FOR SELECT TO nitrous_sys
  USING ((status = 'pronta' AND arquivo <> '' AND expira_em < now()) OR (status = 'gerando'));
CREATE POLICY sys_total ON exportacoes_empresa FOR SELECT TO nitrous_sys USING (arquivo <> '');

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE exportacoes_empresa;
