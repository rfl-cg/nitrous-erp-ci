-- +goose Up
-- nota_envios ganhou dois donos novos em paralelo: a NFS-e (1000, nota_servico_id, com a regra nota_envios_um_documento) e o
-- lançamento financeiro (1115, lancamento_id, com a regra nota_envios_dono_ck). Cada regra ignorava o dono da outra, então o envio
-- da NFS-e violava a 1115 e o do lançamento violava a 1000. Fica uma regra só: cada linha tem exatamente um dono.
ALTER TABLE nota_envios DROP CONSTRAINT nota_envios_um_documento;
ALTER TABLE nota_envios DROP CONSTRAINT nota_envios_dono_ck;
ALTER TABLE nota_envios ADD CONSTRAINT nota_envios_dono_ck CHECK (num_nonnulls(nota_id, nota_servico_id, lancamento_id) = 1);

-- +goose Down
ALTER TABLE nota_envios DROP CONSTRAINT nota_envios_dono_ck;
ALTER TABLE nota_envios ADD CONSTRAINT nota_envios_dono_ck CHECK (num_nonnulls(nota_id, lancamento_id) = 1) NOT VALID;
ALTER TABLE nota_envios ADD CONSTRAINT nota_envios_um_documento CHECK ((nota_id IS NULL) <> (nota_servico_id IS NULL)) NOT VALID;
