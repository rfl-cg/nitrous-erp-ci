import { DIA_FISCAL } from "../datas";

// Preparo comum dos specs de NFS-e: configuração fiscal da loja e XML de NFS-e autorizada (padrão nacional, sem assinatura).

export const CNPJ_LOJA = "11222333000181";

/** CNPJ válido e único por chamada (matriz 0001), para o que a SEFAZ amarra ao CNPJ e não à empresa: o intervalo da consulta
 *  de notas de compras vale para todas as lojas com o mesmo CNPJ, então um spec que roda a consulta não pode dividir o CNPJ_LOJA.
 *  O mesmo vale para quem emite NFS-e: o IdDPS (município, CNPJ, série, número) é único na Sefin, e o emissor simulado o
 *  lembra para todas as empresas; com o CNPJ_LOJA, duas séries sorteadas iguais deixam a segunda nota presa em "enviando". */
export function cnpjUnico() {
  const dv = (b: string) => {
    const s = [...b].reduce((acc, d, i) => acc + Number(d) * (((b.length - i - 1) % 8) + 2), 0);
    return String(s % 11 < 2 ? 0 : 11 - (s % 11));
  };
  let b = String(Math.floor(Math.random() * 1e8)).padStart(8, "0") + "0001";
  b += dv(b);
  return b + dv(b);
}

/** Endereço da loja nos specs fiscais (São Paulo); vai na configuração fiscal e, onde o spec precisa de um endereço qualquer, no destinatário da nota. */
export const enderecoFiscal = {
  cep: "01001000", logradouro: "Rua do Comércio", numero: "100", complemento: "", bairro: "Centro", cidade: "São Paulo", uf: "SP", codigo_municipio: "3550308",
};

/** Endereço da loja nos specs fiscais da Bahia (Salvador): a SEFAZ-BA tem regras próprias (CPF a partir de R$ 500, prazo da contingência, cancelamento fora do prazo). */
export const enderecoFiscalBA = {
  ...enderecoFiscal, cep: "40020000", cidade: "Salvador", uf: "BA", codigo_municipio: "2927408",
};

/** `infoNfe` dos specs que conferem o texto complementar da NF-e do Simples Nacional. */
export const INFO_NFE_SIMPLES = "Documento emitido por ME ou EPP optante pelo Simples Nacional.";

type ExtrasConfigFiscal = {
  /** Regime tributário: 1 (Simples Nacional, o padrão) ou 3 (regime normal). */
  crt?: 1 | 3;
  /** `info_complementar` da NF-e (vazio por padrão). */
  infoNfe?: string;
  /** Endereço da loja (padrão `enderecoFiscal`; a Bahia usa `enderecoFiscalBA`). */
  endereco?: typeof enderecoFiscal;
  telefone?: string;
  email?: string;
};

/** Configuração fiscal da loja (o CNPJ decide o sentido de cada nota); vai por `PUT /v1/fiscal/config`.
 *  Campos que só um spec usa (`csc`, `ibscbs_modo`, `vincular_pagamento`) entram por espalhamento no chamador. */
export function configFiscal(razao: string, fantasia: string, cnpj = CNPJ_LOJA, extras: ExtrasConfigFiscal = {}) {
  const { crt = 1, infoNfe = "", endereco = enderecoFiscal, telefone = "1130000000", email = "fiscal@nitrous.test" } = extras;
  return {
    razao_social: razao, cnpj, fantasia, ie: "123456789", im: "", cnae: "4711302", crt,
    ...endereco,
    telefone, email,
    nfe: { ambiente: 2, serie: 1, ultimo: 0, icms_fora_base_piscofins: false, danfe_simplificado: false, info_complementar: infoNfe },
    nfce: { ambiente: 2, serie: 2, ultimo: 0, id_token: "000001", info_complementar: "" },
    xml_autorizados: [],
  };
}

/** Série da NFS-e desta rodada. O emissor simulado lembra os `IdDPS` enquanto a API estiver no ar e a empresa de teste usa sempre o mesmo CNPJ: cada rodada usa uma série. */
export function serieDaRodada(): number {
  return 100 + Math.floor(Math.random() * 80000);
}

type ExtrasConfigNfse = {
  /** `info_complementar` da NFS-e (vazio por padrão). */
  infoComplementar?: string;
  /** `ibscbs_modo` (o campo só vai no corpo quando o spec o pede, como `"emitir"`). */
  ibscbsModo?: string;
  /** Série (padrão: `serieDaRodada()`, uma por chamada). */
  serie?: number;
};

/** Configuração fictícia da NFS-e (padrão nacional, Simples Nacional, homologação); vai por `PUT /v1/fiscal/nfse/config`. */
export function configNfse(extras: ExtrasConfigNfse = {}) {
  const { infoComplementar = "", ibscbsModo, serie = serieDaRodada() } = extras;
  return {
    ambiente: 2, serie, ultimo: 0, regime: "sn", regime_especial: 0, apuracao: 1, natureza: "tributacao_municipio",
    info_complementar: infoComplementar, im: "123456",
    ...(ibscbsModo === undefined ? {} : { ibscbs_modo: ibscbsModo }),
  };
}

/** NFS-e autorizada fictícia (padrão nacional), sem assinatura, emitida no `DIA_FISCAL`. A lista abre no mês do navegador: o
 *  spec que a confere fixa o relógio (`page.clock.setFixedTime(MEIO_DIA_FISCAL)`). */
export function xmlNFSe(prest: string, prestNome: string, toma: string, tomaNome: string, nNFSe: number, nDPS: number, vServ: string) {
  const chave = `355030${prest}${String(nNFSe).padStart(30, "0")}`;
  return `<?xml version="1.0" encoding="UTF-8"?>
<NFSe xmlns="http://www.sped.fazenda.gov.br/nfse" versao="1.01"><infNFSe Id="NFS${chave}">
<xLocEmi>Sao Paulo</xLocEmi><nNFSe>${nNFSe}</nNFSe><cLocIncid>3550308</cLocIncid><xLocIncid>Sao Paulo</xLocIncid><ambGer>2</ambGer><cStat>100</cStat><dhProc>${DIA_FISCAL}T00:05:30-03:00</dhProc>
<emit><CNPJ>${prest}</CNPJ><IM>123456</IM><xNome>${prestNome}</xNome><enderNac><xLgr>Rua das Flores</xLgr><nro>100</nro><xBairro>Centro</xBairro><cMun>3550308</cMun><UF>SP</UF><CEP>01001000</CEP></enderNac></emit>
<valores><vBC>${vServ}</vBC><pAliqAplic>2.00</pAliqAplic><vISSQN>2.00</vISSQN><vTotalRet>0.00</vTotalRet><vLiq>${vServ}</vLiq></valores>
<DPS versao="1.01"><infDPS Id="DPS${nDPS}"><tpAmb>2</tpAmb><dhEmi>${DIA_FISCAL}T00:05:00-03:00</dhEmi><serie>1</serie><nDPS>${nDPS}</nDPS><dCompet>${DIA_FISCAL}</dCompet><tpEmit>1</tpEmit><cLocEmi>3550308</cLocEmi>
<prest><CNPJ>${prest}</CNPJ></prest>
<toma><CNPJ>${toma}</CNPJ><xNome>${tomaNome}</xNome><end><endNac><cMun>3550308</cMun><CEP>01001000</CEP></endNac><xLgr>Avenida Central</xLgr><nro>50</nro><xBairro>Centro</xBairro></end></toma>
<serv><locPrest><cLocPrestacao>3550308</cLocPrestacao></locPrest><cServ><cTribNac>010101</cTribNac><xDescServ>Manutencao de sistemas sob demanda.</xDescServ></cServ></serv>
<valores><vServPrest><vServ>${vServ}</vServ></vServPrest><trib><tribMun><tribISSQN>1</tribISSQN><tpRetISSQN>1</tpRetISSQN></tribMun></trib></valores>
</infDPS></DPS></infNFSe></NFSe>`;
}
