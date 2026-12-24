-- X-30 · Simples Nacional na Reforma Tributária (NT 2026.005 v1.00, esquema PL 010h v1.03). Duas colunas em fiscal_lojas (tabela que já tem RLS e FK composta):
--  * ibscbs_regime: emit/tpRegimeIBSCBS (C21a). 0 = não informa (regime normal comum, ou Simples sem opção pelo regime regular);
--    1 = Simples (CRT 1 ou 2) com opção pelo regime regular do IBS/CBS; 2, 3 e 4 = regime normal (CRT 3) com opção pendente pelo Simples
--    (2: CRT 1 sem regime regular; 3: CRT 2 sem regime regular; 4: com regime regular). Quem opta ou tem opção pendente é fato do contador: não dá para derivar do CRT.
--  * cativ_sn: det/prod/cAtivSN (I17d), atividade do Simples Nacional aplicada a todos os itens. NULL = não informa (padrão): só vai ao XML
--    depois que a loja grava a atividade confirmada pelo contador (uma atividade errada vira dado tributário errado em nota autorizada).
-- Os campos só vão ao XML de notas emitidas a partir de 14/12/2026 (fiscal.InicioSimplesRTC) e só quando o CRT e o regime os exigem.

-- +goose Up
ALTER TABLE fiscal_lojas
  ADD COLUMN ibscbs_regime smallint NOT NULL DEFAULT 0 CHECK (ibscbs_regime BETWEEN 0 AND 4),
  ADD COLUMN cativ_sn text CHECK (cativ_sn IN ('01','02','03','04','90'));

-- +goose Down
ALTER TABLE fiscal_lojas DROP COLUMN cativ_sn, DROP COLUMN ibscbs_regime;
