-- +goose Up
-- Importar XML de NFS-e (X-07): a nota de serviço emitida em outro sistema entra na lista como 'importada' (aprovada, sem edição).
-- A NFS-e tomada (serviço contratado) entra em notas_compras com tipo 'nfse', que já existe desde a 0012.
ALTER TABLE notas_servico DROP CONSTRAINT notas_servico_origem_check;
ALTER TABLE notas_servico ADD CONSTRAINT notas_servico_origem_check CHECK (origem IN ('manual','venda','importada'));

-- +goose Down
DELETE FROM notas_servico WHERE origem = 'importada';
ALTER TABLE notas_servico DROP CONSTRAINT notas_servico_origem_check;
ALTER TABLE notas_servico ADD CONSTRAINT notas_servico_origem_check CHECK (origem IN ('manual','venda'));
