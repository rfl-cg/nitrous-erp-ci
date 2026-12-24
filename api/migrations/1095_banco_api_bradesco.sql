-- +goose Up
-- CON-02c: Bradesco entra na base de integração bancária por API (F-20/F-21). O Bradesco identifica o beneficiário pelo CNPJ (guardado no campo
-- convenio, que agora aceita até 14 dígitos), pelo produto da cobrança (campo carteira) e pela agência e conta da conta bancária. A conexão do
-- Bradesco nasce desligada (a API exige contrato de cobrança com QR code e credenciais do portal que só o cliente tem).
-- Nenhuma tabela nova: conexões, Pix e avisos seguem os de 0232 e 0233 (RLS, FK composta e teste de isolamento continuam os de lá).
ALTER TABLE banco_api_conexoes DROP CONSTRAINT banco_api_conexoes_convenio_check;
ALTER TABLE banco_api_conexoes ADD CONSTRAINT banco_api_conexoes_convenio_check CHECK (convenio ~ '^[0-9]{0,14}$');

-- +goose Down
ALTER TABLE banco_api_conexoes DROP CONSTRAINT banco_api_conexoes_convenio_check;
ALTER TABLE banco_api_conexoes ADD CONSTRAINT banco_api_conexoes_convenio_check CHECK (convenio ~ '^[0-9]{0,9}$');
