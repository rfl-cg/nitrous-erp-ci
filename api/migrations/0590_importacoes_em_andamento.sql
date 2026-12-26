-- GAP-03 (revisão): a importação de lançamentos por planilha reserva a importação antes de gravar (status `importando`), para dois cliques
-- ou duas abas não importarem duas vezes, e guarda em `criados` o lançamento de cada linha já criada (linha da planilha -> id), para
-- retomar depois de uma queda sem duplicar. Sem tabela nova: só a restrição de status e duas colunas.

-- +goose Up
ALTER TABLE importacoes DROP CONSTRAINT importacoes_status_check;
ALTER TABLE importacoes ADD CONSTRAINT importacoes_status_check CHECK (status IN ('mapeamento','importando','concluida','erro'));
ALTER TABLE importacoes ADD COLUMN criados jsonb NOT NULL DEFAULT '{}';
ALTER TABLE importacoes ADD COLUMN iniciada_at timestamptz;

-- +goose Down
ALTER TABLE importacoes DROP COLUMN iniciada_at;
ALTER TABLE importacoes DROP COLUMN criados;
ALTER TABLE importacoes DROP CONSTRAINT importacoes_status_check;
ALTER TABLE importacoes ADD CONSTRAINT importacoes_status_check CHECK (status IN ('mapeamento','concluida','erro'));
