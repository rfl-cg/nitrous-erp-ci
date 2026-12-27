-- +goose Up
-- CON-02: Banco do Brasil entra na base de integração bancária por API (F-20/F-21). O BB identifica o beneficiário pelo convênio de
-- cobrança, pela carteira (coluna carteira, de 0310) e pela variação da carteira, e exige a chave de aplicação do desenvolvedor
-- (gw-dev-app-key) em toda chamada. Nenhuma tabela nova: conexões, Pix e avisos seguem os de 0232 e 0233 (RLS, FK composta e teste de
-- isolamento continuam os de lá). A chave de aplicação fica cifrada, como o client_secret.
ALTER TABLE banco_api_conexoes
  ADD COLUMN convenio text NOT NULL DEFAULT '' CHECK (convenio ~ '^[0-9]{0,7}$'),
  ADD COLUMN variacao text NOT NULL DEFAULT '' CHECK (variacao ~ '^[0-9]{0,3}$'),
  ADD COLUMN app_key_cifrada bytea;

-- +goose Down
ALTER TABLE banco_api_conexoes DROP COLUMN app_key_cifrada, DROP COLUMN variacao, DROP COLUMN convenio;
