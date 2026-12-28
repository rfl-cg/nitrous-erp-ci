-- ENT-05: avisos ao cliente («saiu para entrega» e «entregue») por WhatsApp. Desligados por padrão; o texto é da empresa e, vazio, vale o padrão
-- do sistema. O envio passa pela fila da mensageria (consentimento, uma mensagem por parada e aviso) e só sai de verdade com o envio real ligado.
-- +goose Up
ALTER TABLE entrega_config
  ADD COLUMN aviso_saida_ativo    boolean NOT NULL DEFAULT false,
  ADD COLUMN aviso_saida_texto    text    NOT NULL DEFAULT '',
  ADD COLUMN aviso_entregue_ativo boolean NOT NULL DEFAULT false,
  ADD COLUMN aviso_entregue_texto text    NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE entrega_config DROP COLUMN aviso_saida_ativo, DROP COLUMN aviso_saida_texto, DROP COLUMN aviso_entregue_ativo, DROP COLUMN aviso_entregue_texto;
