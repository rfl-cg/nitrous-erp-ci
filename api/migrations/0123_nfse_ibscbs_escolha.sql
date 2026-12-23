-- +goose Up
-- X-12b · escolha do cIndOp e do cClassTrib do IBS/CBS na NFS-e. 260 dos 620 NBS vigentes têm mais de uma combinação válida e o cIndOp depende da
-- operação; a escolha é padrão da atividade de serviço (onde o NBS é cadastrado) e pode ser trocada em cada nota. Vazios = a combinação única do NBS.
-- Só colunas em tabelas que já têm RLS e FK composta: nenhuma tabela nova.
ALTER TABLE nfse_atividades
  ADD COLUMN ibscbs_ind_op text NOT NULL DEFAULT '' CHECK (ibscbs_ind_op ~ '^([0-9]{6})?$'),
  ADD COLUMN ibscbs_class_trib text NOT NULL DEFAULT '' CHECK (ibscbs_class_trib ~ '^([0-9]{6})?$');
ALTER TABLE notas_servico
  ADD COLUMN ibscbs_ind_op text NOT NULL DEFAULT '' CHECK (ibscbs_ind_op ~ '^([0-9]{6})?$'),
  ADD COLUMN ibscbs_class_trib text NOT NULL DEFAULT '' CHECK (ibscbs_class_trib ~ '^([0-9]{6})?$');

-- +goose Down
ALTER TABLE notas_servico DROP COLUMN ibscbs_class_trib, DROP COLUMN ibscbs_ind_op;
ALTER TABLE nfse_atividades DROP COLUMN ibscbs_class_trib, DROP COLUMN ibscbs_ind_op;
