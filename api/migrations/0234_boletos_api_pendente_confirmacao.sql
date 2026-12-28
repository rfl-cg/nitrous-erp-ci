-- +goose Up
-- F-20 (revisão): emissão pela API sem resposta do banco (queda de rede, tempo esgotado, erro 5xx) deixa o boleto «pendente_confirmacao»:
-- o título pode existir no banco. A rotina de fundo procura no banco pelo seu número (api_seu_numero) antes de liberar o lançamento.
-- api_seu_numero é o «seuNumero» enviado ao banco: sequência da empresa com zeros à esquerda (única por empresa).
ALTER TABLE boletos DROP CONSTRAINT boletos_situacao_check;
ALTER TABLE boletos ADD CONSTRAINT boletos_situacao_check CHECK (situacao IN ('nao_enviado','enviado','pago','cancelado','protestado','rejeitado','pendente_confirmacao'));
ALTER TABLE boletos ADD COLUMN api_seu_numero text;
UPDATE boletos SET api_seu_numero = left(replace(id::text, '-', ''), 15) WHERE canal = 'api';
CREATE UNIQUE INDEX boletos_api_seu_numero_uq ON boletos (tenant_id, api_seu_numero) WHERE api_seu_numero IS NOT NULL;
-- boletos sem código no banco (reservados ou pendentes) para a conferência
CREATE INDEX boletos_api_sem_codigo_idx ON boletos (tenant_id, conta_bancaria_id) WHERE canal = 'api' AND api_codigo IS NULL AND situacao IN ('nao_enviado','pendente_confirmacao');

-- +goose Down
DROP INDEX boletos_api_sem_codigo_idx, boletos_api_seu_numero_uq;
ALTER TABLE boletos DROP COLUMN api_seu_numero;
UPDATE boletos SET situacao = 'nao_enviado' WHERE situacao = 'pendente_confirmacao';
ALTER TABLE boletos DROP CONSTRAINT boletos_situacao_check;
ALTER TABLE boletos ADD CONSTRAINT boletos_situacao_check CHECK (situacao IN ('nao_enviado','enviado','pago','cancelado','protestado','rejeitado'));
