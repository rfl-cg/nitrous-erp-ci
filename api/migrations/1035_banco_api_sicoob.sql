-- +goose Up
-- CON-02b: Sicoob entra na base de integração bancária por API (F-20/F-21). O Sicoob identifica o beneficiário pelo número do cliente de
-- cobrança (guardado no campo convenio, que agora aceita até 9 dígitos), pela modalidade da cobrança (campo carteira, de 0310) e pela
-- cooperativa e conta da conta bancária. O client_secret passa a poder ficar vazio (a identidade vem do certificado e do client_id).
-- Nenhuma tabela nova: conexões, Pix e avisos seguem os de 0232 e 0233 (RLS, FK composta e teste de isolamento continuam os de lá).
ALTER TABLE banco_api_conexoes DROP CONSTRAINT banco_api_conexoes_convenio_check;
ALTER TABLE banco_api_conexoes ADD CONSTRAINT banco_api_conexoes_convenio_check CHECK (convenio ~ '^[0-9]{0,9}$');

-- +goose Down
ALTER TABLE banco_api_conexoes DROP CONSTRAINT banco_api_conexoes_convenio_check;
ALTER TABLE banco_api_conexoes ADD CONSTRAINT banco_api_conexoes_convenio_check CHECK (convenio ~ '^[0-9]{0,7}$');
