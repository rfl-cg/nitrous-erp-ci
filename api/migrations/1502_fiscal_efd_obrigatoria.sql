-- SPED-FECEP: optante pelo Simples Nacional (CRT 1) é dispensado da EFD ICMS/IPI por padrão (o ICMS vai no DAS; Protocolo ICMS 03/2011, cláusula segunda, e RICMS-BA art. 248, redação do Decreto 22.522/2023, DOE 30/12/2023).
-- `efd_obrigatoria` liga a EFD para o Simples que a UF ou o fisco exija (ex.: intimação). Regime normal (CRT 3) e Simples com
-- excesso de sublimite (CRT 2) sempre escrituram, sem depender desta chave.

-- +goose Up
ALTER TABLE fiscal_lojas ADD COLUMN efd_obrigatoria boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE fiscal_lojas DROP COLUMN efd_obrigatoria;
