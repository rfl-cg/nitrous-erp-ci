-- SEG-14 (auditoria L3): o cadastro dinâmico de clientes OAuth é aberto, e a limpeza dos que nunca tiveram concessão roda como
-- nitrous_sys (iam.ExpurgarClientesOAuth). A 0038 deu só SELECT e INSERT; a tabela é global (sem RLS), então basta o DELETE.

-- +goose Up
GRANT DELETE ON oauth_clients TO nitrous_sys;

-- +goose Down
REVOKE DELETE ON oauth_clients FROM nitrous_sys;
