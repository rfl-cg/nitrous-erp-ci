-- CV-05: cada conta do canal aponta para o intermediador da NF-e (cadastro Fiscal › Intermediadores, CV-02). Criado sozinho na
-- primeira importação (CNPJ oficial do canal e o identificador do vendedor no canal) e editável em Fiscal.
-- +goose Up
ALTER TABLE mkt_contas ADD COLUMN intermediador_id uuid REFERENCES fiscal_intermediadores(id);

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE mkt_contas DROP COLUMN intermediador_id;
