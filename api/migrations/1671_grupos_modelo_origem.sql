-- +goose Up
-- PERM-23 (Permissões v2, docs/modulos/permissoes-v2.md §17): de que modelo do sistema o grupo nasceu e em que versão do modelo. O catálogo de
-- modelos é código (acesso/modelos.go); aqui ficam só as colunas de origem. Nada muda: todo grupo existente nasce sem origem e não há vínculo
-- vivo: mudar o modelo no sistema nunca muda o grupo da empresa sozinho.
ALTER TABLE grupos_acesso
  ADD COLUMN modelo_origem text CHECK (modelo_origem IS NULL OR char_length(modelo_origem) BETWEEN 2 AND 60),
  ADD COLUMN modelo_versao int  CHECK (modelo_versao IS NULL OR modelo_versao > 0),
  ADD CONSTRAINT grupos_acesso_modelo_junto CHECK ((modelo_origem IS NULL) = (modelo_versao IS NULL));

-- +goose Down
ALTER TABLE grupos_acesso DROP CONSTRAINT grupos_acesso_modelo_junto, DROP COLUMN modelo_versao, DROP COLUMN modelo_origem;
