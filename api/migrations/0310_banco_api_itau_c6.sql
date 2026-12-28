-- +goose Up
-- F-21: Itaú e C6 entram na base de integração bancária por API (F-20). O Itaú monta a cobrança com a carteira de cobrança da conexão
-- (agência e conta saem da conta bancária). Nenhuma tabela nova: as conexões, os Pix e os avisos de F-20 já servem aos três bancos
-- (RLS, FK composta e teste de isolamento continuam os de 0232 e 0233).
ALTER TABLE banco_api_conexoes ADD COLUMN carteira text NOT NULL DEFAULT '' CHECK (carteira ~ '^[0-9]{0,3}$');

-- +goose Down
ALTER TABLE banco_api_conexoes DROP COLUMN carteira;
