-- CH: ciclo de vida das instâncias da Evolution (uma por empresa) e retenção dos PDFs enviados.
-- instancia_criada marca que a instância existe de fato na Evolution (conta no teto da plataforma); desconectado_em marca desde
-- quando o número está desconectado. Uma rotina apaga a instância parada há 7 dias (canal desligado ou número desconectado).
-- arquivo_apagado_em marca o PDF do pedido já removido do armazenamento (retenção de 90 dias).

-- +goose Up
ALTER TABLE msg_canais
  ADD COLUMN instancia_criada boolean NOT NULL DEFAULT false,
  ADD COLUMN desconectado_em  timestamptz;
ALTER TABLE msg_outbox ADD COLUMN arquivo_apagado_em timestamptz;

-- A rotina roda entre empresas (nitrous_sys): lê só o necessário e só altera o marcador de instância e o de arquivo apagado.
GRANT SELECT (tipo, instancia_criada, desconectado_em, atualizado_em) ON msg_canais TO nitrous_sys;
GRANT UPDATE (instancia_criada, desconectado_em) ON msg_canais TO nitrous_sys;
CREATE POLICY sys_instancia_marcar ON msg_canais FOR UPDATE TO nitrous_sys USING (instancia IS NOT NULL) WITH CHECK (instancia IS NOT NULL);
-- (o caminho do arquivo, arquivo_ref, o papel entre empresas não lê: a limpeza dos PDFs lê e marca dentro de cada empresa)
GRANT SELECT (origem, criado_em, arquivo_apagado_em, tipo_mensagem) ON msg_outbox TO nitrous_sys;

-- +goose Down
DROP POLICY sys_instancia_marcar ON msg_canais;
ALTER TABLE msg_outbox DROP COLUMN arquivo_apagado_em;
ALTER TABLE msg_canais DROP COLUMN instancia_criada, DROP COLUMN desconectado_em;
