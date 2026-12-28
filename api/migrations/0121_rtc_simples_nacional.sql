-- +goose Up
-- X-12 · dados de referência do IBS/CBS (simples nacional), importados da calculadora da Receita Federal
-- (calculadora-rtc-regime-regular 1.7.2 de 2026-11-18, commit f1eebd7, base até a migration V0073 do Flyway; licença MIT, ver THIRD_PARTY_NOTICES.md).
-- Gerado por scripts/ibscbs-importar-receita.py; não edite à mão. Tabelas globais (sem tenant_id), SOMENTE LEITURA para o papel da aplicação.
-- Tabelas: rtc_sn_regime_apuracao (5), rtc_sn_enquadramento (11), rtc_sn_tipo_receita_bruta (14), rtc_sn_atividade (15), rtc_sn_tipo_dfe_atividade (29), rtc_sn_tipo_dfe_calculo (8), rtc_sn_situacao_iss (10), rtc_sn_transicao_compra_gov (6).
CREATE TABLE rtc_sn_regime_apuracao (
  id integer NOT NULL,
  codigo text NOT NULL,
  descricao text NOT NULL,
  calcula_tributos boolean NOT NULL,
  gera_ibs boolean,
  destino_devido text,
  destino_pendente_suspenso text,
  inicio_vigencia date NOT NULL,
  fim_vigencia date,
  PRIMARY KEY (id)
);
CREATE TABLE rtc_sn_enquadramento (
  id integer NOT NULL,
  vocabulario_regime text NOT NULL,
  crt integer,
  tpregimeibscbs integer,
  opsimpnac integer,
  regapibscbssn integer,
  regime_apuracao_id integer NOT NULL,
  inicio_vigencia date NOT NULL,
  fim_vigencia date,
  PRIMARY KEY (id),
  FOREIGN KEY (regime_apuracao_id) REFERENCES rtc_sn_regime_apuracao(id)
);
CREATE INDEX rtc_sn_enquadramento_regime_apuracao_id_idx ON rtc_sn_enquadramento (regime_apuracao_id);
CREATE TABLE rtc_sn_tipo_receita_bruta (
  id integer NOT NULL,
  tp_rbsn integer NOT NULL,
  descricao text NOT NULL,
  compoe_receita boolean NOT NULL,
  is_compoe_receita boolean NOT NULL,
  fator_receita numeric NOT NULL,
  pendente_suspenso boolean NOT NULL,
  exige_aliquota boolean NOT NULL,
  vedado_nao_tributavel boolean NOT NULL,
  inicio_vigencia date NOT NULL,
  fim_vigencia date,
  vocabulario_regime text,
  PRIMARY KEY (id)
);
CREATE TABLE rtc_sn_atividade (
  id integer NOT NULL,
  ordem integer NOT NULL,
  descricao text NOT NULL,
  anexo_sem_fator_r text,
  anexo_com_fator_r text,
  rotulo text NOT NULL,
  rotulo_curto text NOT NULL,
  c_ativ_sn text,
  nao_tributavel boolean NOT NULL,
  inicio_vigencia date NOT NULL,
  fim_vigencia date,
  iss_no_simples boolean NOT NULL,
  admite_beneficio_municipal boolean NOT NULL,
  PRIMARY KEY (id)
);
CREATE TABLE rtc_sn_tipo_dfe_atividade (
  id integer NOT NULL,
  atividade_id integer NOT NULL,
  tipo_dfe_id integer NOT NULL,
  inicio_vigencia date NOT NULL,
  fim_vigencia date,
  PRIMARY KEY (id),
  FOREIGN KEY (tipo_dfe_id) REFERENCES rtc_tipo_dfe(id),
  FOREIGN KEY (atividade_id) REFERENCES rtc_sn_atividade(id)
);
CREATE INDEX rtc_sn_tipo_dfe_atividade_tipo_dfe_id_idx ON rtc_sn_tipo_dfe_atividade (tipo_dfe_id);
CREATE INDEX rtc_sn_tipo_dfe_atividade_atividade_id_idx ON rtc_sn_tipo_dfe_atividade (atividade_id);
CREATE TABLE rtc_sn_tipo_dfe_calculo (
  id integer NOT NULL,
  tipo_dfe_id integer NOT NULL,
  inicio_vigencia date NOT NULL,
  fim_vigencia date,
  vocabulario_regime text NOT NULL,
  casas_aliquota_calculo integer,
  maximo_itens integer,
  admite_is boolean NOT NULL,
  PRIMARY KEY (id),
  FOREIGN KEY (tipo_dfe_id) REFERENCES rtc_tipo_dfe(id)
);
CREATE INDEX rtc_sn_tipo_dfe_calculo_tipo_dfe_id_idx ON rtc_sn_tipo_dfe_calculo (tipo_dfe_id);
CREATE TABLE rtc_sn_situacao_iss (
  id integer NOT NULL,
  campo text NOT NULL,
  valor integer NOT NULL,
  regra text NOT NULL,
  tipo_aliquota text NOT NULL,
  ordem integer NOT NULL,
  inicio_vigencia date NOT NULL,
  fim_vigencia date,
  PRIMARY KEY (id)
);
CREATE TABLE rtc_sn_transicao_compra_gov (
  id integer NOT NULL,
  fator numeric NOT NULL,
  inicio_vigencia date NOT NULL,
  fim_vigencia date,
  PRIMARY KEY (id)
);
INSERT INTO rtc_sn_regime_apuracao (id, codigo, descricao, calcula_tributos, gera_ibs, destino_devido, destino_pendente_suspenso, inicio_vigencia, fim_vigencia) VALUES
(1, 'SN_PLENO', 'Simples Nacional', true, true, 'DEVIDO', 'PENDENTE_SUSPENSO', '2027-01-01', NULL),
(2, 'SN_SUBLIMITE', 'Simples Nacional - excesso de sublimite de receita bruta (IBS declarado pelo emitente no gIBSCBS, fora do evento)', true, false, 'DEVIDO', 'PENDENTE_SUSPENSO', '2027-01-01', NULL),
(3, 'PENDENTE', 'Regime Normal com opção pelo Simples Nacional pendente (valores integralmente pendentes/suspensos; exportação indireta resulta em tudo zero - literal nas fórmulas P32/P33 da NT)', true, true, 'PENDENTE_SUSPENSO', 'ZERO', '2027-01-01', NULL),
(4, 'PENDENTE_SUBLIMITE', 'Opção pelo Simples Nacional pendente, só a CBS pelo Simples (hipótese: CBS integralmente pendente/suspensa; IBS fora do evento)', true, false, 'PENDENTE_SUSPENSO', 'ZERO', '2027-01-01', NULL),
(5, 'SOMENTE_RECEITA', 'Regime regular do IBS e da CBS: só a receita bruta, sem cálculo de tributos', false, NULL, NULL, NULL, '2027-01-01', NULL);
INSERT INTO rtc_sn_enquadramento (id, vocabulario_regime, crt, tpregimeibscbs, opsimpnac, regapibscbssn, regime_apuracao_id, inicio_vigencia, fim_vigencia) VALUES
(1, 'CRT', 1, NULL, NULL, NULL, 1, '2027-01-01', NULL),
(2, 'CRT', 2, NULL, NULL, NULL, 2, '2027-01-01', NULL),
(3, 'CRT', 1, 1, NULL, NULL, 5, '2027-01-01', NULL),
(4, 'CRT', 2, 1, NULL, NULL, 5, '2027-01-01', NULL),
(5, 'CRT', 3, 2, NULL, NULL, 3, '2027-01-01', NULL),
(6, 'NFSE', NULL, NULL, 3, 1, 1, '2027-01-01', NULL),
(7, 'NFSE', NULL, NULL, 3, 2, 2, '2027-01-01', NULL),
(8, 'NFSE', NULL, NULL, 3, 3, 5, '2027-01-01', NULL),
(9, 'NFSE', NULL, NULL, 4, 1, 3, '2027-01-01', NULL),
(10, 'NFSE', NULL, NULL, 4, 2, 4, '2027-01-01', NULL),
(11, 'NFSE', NULL, NULL, 4, 3, 5, '2027-01-01', NULL);
INSERT INTO rtc_sn_tipo_receita_bruta (id, tp_rbsn, descricao, compoe_receita, is_compoe_receita, fator_receita, pendente_suspenso, exige_aliquota, vedado_nao_tributavel, inicio_vigencia, fim_vigencia, vocabulario_regime) VALUES
(1, 0, 'Não é receita bruta', false, false, 0, false, false, false, '2027-01-01', NULL, NULL),
(2, 1, 'Receita bruta - interna', true, false, 1, false, true, true, '2027-01-01', NULL, NULL),
(3, 2, 'Receita bruta - interna sem cálculo de IBS e CBS', true, false, 0, false, false, true, '2027-01-01', NULL, NULL),
(4, 3, 'Receita bruta - exportação direta', true, false, 0, false, false, true, '2027-01-01', NULL, NULL),
(5, 4, 'Receita bruta - exportação indireta', true, false, 1, true, true, true, '2027-01-01', NULL, NULL),
(6, 5, 'Receita bruta - mercado interno e exportação', true, false, 0.5, false, true, true, '2027-01-01', NULL, NULL),
(7, 9, 'Fornecimento incompatível com SN', true, false, 0, false, false, false, '2027-01-01', NULL, NULL),
(8, 0, 'Não é receita bruta', false, false, 0, false, false, false, '2027-01-01', NULL, 'NFSE'),
(9, 1, 'Receita bruta - interna', true, false, 1, false, true, true, '2027-01-01', NULL, 'NFSE'),
(10, 2, 'Receita bruta - interna sem cálculo de IBS e CBS', true, false, 0, false, false, true, '2027-01-01', NULL, 'NFSE'),
(11, 3, 'Receita bruta - exportação direta', true, false, 0, false, false, true, '2027-01-01', NULL, 'NFSE'),
(12, 4, 'Receita bruta - exportação indireta', true, false, 0, false, false, true, '2027-01-01', NULL, 'NFSE'),
(13, 5, 'Receita bruta - mercado interno e exportação', true, false, 0, false, false, true, '2027-01-01', NULL, 'NFSE'),
(14, 9, 'Fornecimento incompatível com SN', true, false, 0, false, false, false, '2027-01-01', NULL, 'NFSE');
INSERT INTO rtc_sn_atividade (id, ordem, descricao, anexo_sem_fator_r, anexo_com_fator_r, rotulo, rotulo_curto, c_ativ_sn, nao_tributavel, inicio_vigencia, fim_vigencia, iss_no_simples, admite_beneficio_municipal) VALUES
(1, 1, 'Revenda de mercadorias, venda de mercadorias industrializadas pelo contribuinte', 'I', NULL, 'I', 'I', '01', false, '2027-01-01', NULL, false, false),
(2, 2, 'Operações com os demais bens materiais, sem incidência de ICMS', 'I', NULL, 'I, menos ICMS', 'I', '02', false, '2027-01-01', NULL, false, false),
(3, 3, 'Venda de mercadorias industrializadas pelo contribuinte, com industrialização incentivada na Zona Franca de Manaus', 'II', NULL, 'II', 'II', '03', false, '2027-01-01', NULL, false, false),
(4, 4, 'Operações com os demais bens materiais, com industrialização incentivada na Zona Franca de Manaus, sem incidência de ICMS', 'II', NULL, 'II, menos ICMS', 'II', '04', false, '2027-01-01', NULL, false, false),
(5, 5, 'Prestação de serviços de transporte intermunicipal e interestadual de carga ou de passageiros autorizados no inciso VI do art. 17 da LC 123', 'III', NULL, 'III, menos ISS, mais ICMS do I', 'III', '05', false, '2027-01-01', NULL, false, false),
(6, 6, 'Prestação de serviços de comunicação', 'III', NULL, 'III, menos ISS, mais ICMS do I', 'III', '06', false, '2027-01-01', NULL, false, false),
(7, 7, 'Prestação de serviços, cessão de direitos, de uso ou de espaço com incidência do ISS, tributados exclusivamente pelo Anexo III', 'III', NULL, 'III', 'III', '07', false, '2027-01-01', NULL, true, false),
(8, 8, 'Prestação de serviços contábeis autorizados a pagar o ISS em valor fixo em guia do Município', 'III', NULL, 'III, menos o ISS', 'III', '08', false, '2027-01-01', NULL, false, false),
(9, 9, 'Prestação de serviços — Sujeitos ao Fator "R"', 'V', 'III', 'III ou V', 'III ou V', '09', false, '2027-01-01', NULL, true, false),
(10, 10, 'Prestação de serviços de transporte municipal rodoviário, metroviário, ferroviário e aquaviário de passageiros relacionados no subitem 16.01 da lista anexa à LC 116/2003', 'III', NULL, 'III', 'III', '10', false, '2027-01-01', NULL, true, false),
(11, 11, 'Locação de bens móveis e operações com serviços, bens imateriais e direitos, inclusive com bens imóveis, sem incidência de ISS', 'III', NULL, 'III, menos o ISS', 'III', '11', false, '2027-01-01', NULL, false, false),
(12, 12, 'Prestação de serviços da área da construção civil relacionados nos subitens 7.02 e 7.05 da lista anexa à LC 116/2003', 'III', NULL, 'III', 'III', '12', false, '2027-01-01', NULL, true, true),
(13, 13, 'Prestação de serviços da área da construção civil relacionados nos subitens 7.02 e 7.05 da lista anexa à LC 116/2003', 'IV', NULL, 'IV', 'IV', '13', false, '2027-01-01', NULL, true, true),
(14, 14, 'Prestação de serviços', 'IV', NULL, 'IV', 'IV', '14', false, '2027-01-01', NULL, true, false),
(15, 15, 'Operações não Tributáveis', NULL, NULL, 'Não tributável', 'Não tributável', '90', true, '2027-01-01', NULL, false, false);
INSERT INTO rtc_sn_tipo_dfe_atividade (id, atividade_id, tipo_dfe_id, inicio_vigencia, fim_vigencia) VALUES
(1, 1, 2, '2027-01-01', NULL),
(2, 1, 3, '2027-01-01', NULL),
(3, 2, 2, '2027-01-01', NULL),
(4, 2, 3, '2027-01-01', NULL),
(5, 3, 2, '2027-01-01', NULL),
(6, 3, 3, '2027-01-01', NULL),
(7, 4, 2, '2027-01-01', NULL),
(8, 4, 3, '2027-01-01', NULL),
(9, 15, 2, '2027-01-01', NULL),
(10, 15, 3, '2027-01-01', NULL),
(11, 7, 10, '2027-01-01', NULL),
(12, 8, 10, '2027-01-01', NULL),
(13, 9, 10, '2027-01-01', NULL),
(14, 10, 10, '2027-01-01', NULL),
(15, 11, 10, '2027-01-01', NULL),
(16, 12, 10, '2027-01-01', NULL),
(17, 13, 10, '2027-01-01', NULL),
(18, 14, 10, '2027-01-01', NULL),
(19, 15, 10, '2027-01-01', NULL),
(20, 5, 4, '2027-01-01', NULL),
(21, 5, 5, '2027-01-01', NULL),
(22, 5, 6, '2027-01-01', NULL),
(23, 5, 8, '2027-01-01', NULL),
(24, 6, 12, '2027-01-01', NULL),
(25, 15, 4, '2027-01-01', NULL),
(26, 15, 5, '2027-01-01', NULL),
(27, 15, 6, '2027-01-01', NULL),
(28, 15, 8, '2027-01-01', NULL),
(29, 15, 12, '2027-01-01', NULL);
INSERT INTO rtc_sn_tipo_dfe_calculo (id, tipo_dfe_id, inicio_vigencia, fim_vigencia, vocabulario_regime, casas_aliquota_calculo, maximo_itens, admite_is) VALUES
(1, 2, '2027-01-01', NULL, 'CRT', NULL, NULL, true),
(2, 3, '2027-01-01', NULL, 'CRT', NULL, NULL, true),
(3, 10, '2027-01-01', NULL, 'NFSE', 2, 1, false),
(4, 4, '2027-01-01', NULL, 'CRT', NULL, NULL, true),
(5, 5, '2027-01-01', NULL, 'CRT', NULL, NULL, true),
(6, 6, '2027-01-01', NULL, 'CRT', NULL, NULL, true),
(7, 8, '2027-01-01', NULL, 'CRT', NULL, NULL, true),
(8, 12, '2027-01-01', NULL, 'CRT', NULL, NULL, true);
INSERT INTO rtc_sn_situacao_iss (id, campo, valor, regra, tipo_aliquota, ordem, inicio_vigencia, fim_vigencia) VALUES
(1, 'CRT', 2, 'ISS_FORA_DO_SIMPLES', 'SEM_REDISTRIBUICAO', 4, '2027-01-01', NULL),
(2, 'regApIBSCBSSN', 2, 'ISS_FORA_DO_SIMPLES', 'SEM_REDISTRIBUICAO', 4, '2027-01-01', NULL),
(3, 'regApTribSN', 2, 'ISS_FORA_DO_SIMPLES', 'SEM_REDISTRIBUICAO', 4, '2027-01-01', NULL),
(4, 'regApTribSN', 3, 'ISS_FORA_DO_SIMPLES', 'SEM_REDISTRIBUICAO', 4, '2027-01-01', NULL),
(5, 'tribISSQN', 2, 'ISS_NAO_INCIDE', 'SEM_REDISTRIBUICAO', 6, '2027-01-01', NULL),
(6, 'tribISSQN', 3, 'ISS_NAO_INCIDE', 'SEM_REDISTRIBUICAO', 6, '2027-01-01', NULL),
(7, 'tribISSQN', 4, 'ISS_NAO_INCIDE', 'SEM_REDISTRIBUICAO', 6, '2027-01-01', NULL),
(8, 'tpBM', 1, 'ISENCAO_MUNICIPAL', 'SEM_REDISTRIBUICAO', 7, '2027-01-01', NULL),
(9, 'tpRetISSQN', 2, 'ISS_RETIDO', 'SEM_REDISTRIBUICAO', 8, '2027-01-01', NULL),
(10, 'tpRetISSQN', 3, 'ISS_RETIDO', 'SEM_REDISTRIBUICAO', 8, '2027-01-01', NULL);
INSERT INTO rtc_sn_transicao_compra_gov (id, fator, inicio_vigencia, fim_vigencia) VALUES
(1, 0, '2027-01-01', '2028-12-31'),
(2, 0.1, '2029-01-01', '2029-12-31'),
(3, 0.2, '2030-01-01', '2030-12-31'),
(4, 0.3, '2031-01-01', '2031-12-31'),
(5, 0.4, '2032-01-01', '2032-12-31'),
(6, 1, '2033-01-01', NULL);
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON rtc_sn_regime_apuracao, rtc_sn_enquadramento, rtc_sn_tipo_receita_bruta, rtc_sn_atividade, rtc_sn_tipo_dfe_atividade, rtc_sn_tipo_dfe_calculo, rtc_sn_situacao_iss, rtc_sn_transicao_compra_gov FROM nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE rtc_sn_transicao_compra_gov;
DROP TABLE rtc_sn_situacao_iss;
DROP TABLE rtc_sn_tipo_dfe_calculo;
DROP TABLE rtc_sn_tipo_dfe_atividade;
DROP TABLE rtc_sn_atividade;
DROP TABLE rtc_sn_tipo_receita_bruta;
DROP TABLE rtc_sn_enquadramento;
DROP TABLE rtc_sn_regime_apuracao;
