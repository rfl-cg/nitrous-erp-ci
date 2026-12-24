-- +goose Up
-- X-12 · configuração do IBS/CBS por loja (NF-e/NFC-e e NFS-e). Nenhuma tabela nova: só colunas em tabelas que já têm RLS e FK composta.
--  * fiscal_lojas.ibscbs_modo: 'nenhum' não calcula; 'informativo' (padrão: é o que já valia) calcula e mostra, sem ir ao XML; 'emitir' preenche
--    os grupos IBSCBS e IBSCBSTot da NF-e/NFC-e (só CRT 3; o contador libera depois da homologação).
--  * fiscal_lojas.ibscbs_sn_p_ibs / ibscbs_sn_p_cbs: alíquotas efetivas do Simples Nacional (PGDAS), pontos percentuais, para o evento de
--    tributação do Simples (vale a partir de 01/01/2027); vazias = não calcula.
--  * nfse_lojas.ibscbs_modo: o mesmo para a DPS da NFS-e ('nenhum' por padrão; só vale em homologação até o XSD de produção trazer o grupo).
ALTER TABLE fiscal_lojas
  ADD COLUMN ibscbs_modo text NOT NULL DEFAULT 'informativo' CHECK (ibscbs_modo IN ('nenhum','informativo','emitir')),
  ADD COLUMN ibscbs_sn_p_ibs numeric CHECK (ibscbs_sn_p_ibs BETWEEN 0 AND 100),
  ADD COLUMN ibscbs_sn_p_cbs numeric CHECK (ibscbs_sn_p_cbs BETWEEN 0 AND 100);
ALTER TABLE nfse_lojas
  ADD COLUMN ibscbs_modo text NOT NULL DEFAULT 'nenhum' CHECK (ibscbs_modo IN ('nenhum','informativo','emitir'));

-- +goose Down
ALTER TABLE nfse_lojas DROP COLUMN ibscbs_modo;
ALTER TABLE fiscal_lojas DROP COLUMN ibscbs_sn_p_cbs, DROP COLUMN ibscbs_sn_p_ibs, DROP COLUMN ibscbs_modo;
