-- +goose Up
-- F-08: Pix com QR estático. A chave Pix já mora em contas_bancarias (0011); aqui só entra o modelo de e-mail "pix"
-- (com o copia e cola). Quem ainda não editou o modelo usa o texto padrão do service.
ALTER TABLE modelos_email DROP CONSTRAINT modelos_email_modelo_check;
ALTER TABLE modelos_email ADD CONSTRAINT modelos_email_modelo_check CHECK (modelo IN ('cotacao','compra','boleto','link_pagamento','pix'));

-- +goose Down
DELETE FROM modelos_email WHERE modelo = 'pix';
ALTER TABLE modelos_email DROP CONSTRAINT modelos_email_modelo_check;
ALTER TABLE modelos_email ADD CONSTRAINT modelos_email_modelo_check CHECK (modelo IN ('cotacao','compra','boleto','link_pagamento'));
