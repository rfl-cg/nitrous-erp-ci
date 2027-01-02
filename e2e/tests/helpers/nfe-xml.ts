// XMLs de NF-e fictícios para os E2E de importação (CNPJs e nomes de teste; nada de dados reais).
import { DIA_FISCAL } from "../datas";

/** Chave de acesso com dígito verificador (módulo 11) para XMLs de teste. O AAMM da chave sai do dia do documento (`dia`, padrão `DIA_FISCAL`). */
export function chave(cnpj: string, numero: number, dia: string = DIA_FISCAL) {
  const base = `35${dia.slice(2, 4)}${dia.slice(5, 7)}${cnpj}55${String(1).padStart(3, "0")}${String(numero).padStart(9, "0")}1${"12345678"}`;
  let soma = 0;
  let peso = 2;
  for (let i = base.length - 1; i >= 0; i--) {
    soma += Number(base[i]) * peso;
    peso = peso === 9 ? 2 : peso + 1;
  }
  const r = soma % 11;
  return base + (r < 2 ? 0 : 11 - r);
}

/** O que muda de um XML para outro; tudo opcional, e sem opção o XML é o de sempre (Simples, homologação, dia fiscal). */
export type OpcoesXmlNota = {
  /** Valor do ICMS no total. Padrão: «0.00» no Simples e «3.60» no regime normal. */
  vICMS?: string;
  /** Dia da emissão e do recebimento (AAAA-MM-DD), que também dá o AAMM da chave. Padrão: `DIA_FISCAL`. */
  dia?: string;
  /** Ambiente da emissão: 1 produção, 2 homologação (padrão). */
  tpAmb?: 1 | 2;
  /** Regime do emitente: 1 Simples Nacional (padrão), 3 regime normal. */
  crt?: 1 | 3;
  /** «simples»: ICMSSN102 e PIS/COFINS outras operações (padrão). «normal»: ICMS00 a 18%, PIS 1,65% e COFINS 7,6% sobre 20,00. */
  tributacao?: "simples" | "normal";
  /** O item único da nota. Padrão: código «XML<número>», «Produto do XML <número>», NCM 61091000. */
  item?: { codigo?: string; nome?: string; ncm?: string };
};

const IMPOSTO = {
  simples: `<imposto><ICMS><ICMSSN102><orig>0</orig><CSOSN>102</CSOSN></ICMSSN102></ICMS><PIS><PISOutr><CST>49</CST><vBC>0.00</vBC><pPIS>0.00</pPIS><vPIS>0.00</vPIS></PISOutr></PIS><COFINS><COFINSOutr><CST>49</CST><vBC>0.00</vBC><pCOFINS>0.00</pCOFINS><vCOFINS>0.00</vCOFINS></COFINSOutr></COFINS></imposto>`,
  normal: `<imposto><ICMS><ICMS00><orig>0</orig><CST>00</CST><modBC>3</modBC><vBC>20.00</vBC><pICMS>18.00</pICMS><vICMS>3.60</vICMS></ICMS00></ICMS><PIS><PISAliq><CST>01</CST><vBC>20.00</vBC><pPIS>1.65</pPIS><vPIS>0.33</vPIS></PISAliq></PIS><COFINS><COFINSAliq><CST>01</CST><vBC>20.00</vBC><pCOFINS>7.60</pCOFINS><vCOFINS>1.52</vCOFINS></COFINSAliq></COFINS></imposto>`,
};

/** NF-e autorizada de um item (2 × 10,00), com protocolo. A lista abre no mês do navegador: o spec que a confere fixa o relógio. */
export function xmlNota(emit: string, emitNome: string, dest: string, destNome: string, numero: number, opcoes: OpcoesXmlNota = {}) {
  const { dia = DIA_FISCAL, tpAmb = 2, crt = 1, tributacao = "simples", item = {} } = opcoes;
  const normal = tributacao === "normal";
  const vICMS = opcoes.vICMS ?? (normal ? "3.60" : "0.00");
  const vBC = normal ? "20.00" : "0.00";
  const { codigo = `XML${numero}`, nome = `Produto do XML ${numero}`, ncm = "61091000" } = item;
  const quando = `${dia}T10:00:00`;
  const k = chave(emit, numero, dia);
  return `<?xml version="1.0" encoding="UTF-8"?>
<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><NFe><infNFe Id="NFe${k}" versao="4.00">
<ide><cUF>35</cUF><natOp>Venda de mercadoria</natOp><mod>55</mod><serie>1</serie><nNF>${numero}</nNF><dhEmi>${quando}-03:00</dhEmi><tpNF>1</tpNF><idDest>1</idDest><finNFe>1</finNFe><indFinal>0</indFinal><indPres>1</indPres><tpAmb>${tpAmb}</tpAmb></ide>
<emit><CNPJ>${emit}</CNPJ><xNome>${emitNome}</xNome><IE>123456789</IE><enderEmit><xLgr>Rua B</xLgr><nro>1</nro><xBairro>Centro</xBairro><cMun>3550308</cMun><xMun>Sao Paulo</xMun><UF>SP</UF><CEP>01001000</CEP></enderEmit><CRT>${crt}</CRT></emit>
<dest><CNPJ>${dest}</CNPJ><xNome>${destNome}</xNome><enderDest><xLgr>Rua A</xLgr><nro>10</nro><xBairro>Centro</xBairro><cMun>3550308</cMun><xMun>Sao Paulo</xMun><UF>SP</UF><CEP>01001000</CEP></enderDest><indIEDest>9</indIEDest></dest>
<det nItem="1"><prod><cProd>${codigo}</cProd><cEAN>SEM GTIN</cEAN><xProd>${nome}</xProd><NCM>${ncm}</NCM><CFOP>5102</CFOP><uCom>UN</uCom><qCom>2.0000</qCom><vUnCom>10.0000000000</vUnCom><vProd>20.00</vProd><indTot>1</indTot></prod>
${IMPOSTO[tributacao]}</det>
<total><ICMSTot><vBC>${vBC}</vBC><vICMS>${vICMS}</vICMS><vProd>20.00</vProd><vNF>20.00</vNF></ICMSTot></total>
<transp><modFrete>9</modFrete></transp><pag><detPag><tPag>01</tPag><vPag>20.00</vPag></detPag></pag>
</infNFe></NFe><protNFe versao="4.00"><infProt><tpAmb>${tpAmb}</tpAmb><chNFe>${k}</chNFe><dhRecbto>${quando}-03:00</dhRecbto><nProt>135000000000001</nProt><cStat>100</cStat></infProt></protNFe></nfeProc>`;
}
