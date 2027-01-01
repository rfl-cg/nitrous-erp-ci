import { compacta, diaDoMes, fimDoMes } from "../datas";

/** Linha do extrato: `data` em AAAAMMDD (`compacta`), `valor` com ponto e sinal (débito negativo). */
export type LinhaOfx = { data: string; valor: string; fitid: string; memo: string };

/** Período (AAAAMMDD) e saldo final do extrato; sem eles, o mês corrente e 1000.00. */
export type PeriodoOfx = { inicio?: string; fim?: string; saldo?: string };

/**
 * Extrato OFX (SGML 1.02, o formato antigo dos bancos brasileiros: valores sem tag de fechamento) com as linhas dadas
 * (por padrão no mês corrente), para importar pela tela ou pela API (`multipart` com `conta_id` e `arquivo`).
 */
export function ofx(linhas: LinhaOfx[], opcoes: PeriodoOfx = {}): string {
  const { inicio = compacta(diaDoMes(1)), fim = compacta(fimDoMes()), saldo = "1000.00" } = opcoes;
  return [
    "OFXHEADER:100\nDATA:OFXSGML\nVERSION:102\nSECURITY:NONE\nENCODING:USASCII\nCHARSET:1252\nCOMPRESSION:NONE\nOLDFILEUID:NONE\nNEWFILEUID:NONE\n",
    `<OFX><SIGNONMSGSRSV1><SONRS><STATUS><CODE>0<SEVERITY>INFO</STATUS><DTSERVER>${compacta(diaDoMes(8))}120000[-3:BRT]<LANGUAGE>POR<FI><ORG>Banco Teste<FID>999</FI></SONRS></SIGNONMSGSRSV1>`,
    "<BANKMSGSRSV1><STMTTRNRS><TRNUID>1<STATUS><CODE>0<SEVERITY>INFO</STATUS><STMTRS><CURDEF>BRL",
    "<BANKACCTFROM><BANKID>0999<BRANCHID>1234<ACCTID>00056789-0<ACCTTYPE>CHECKING</BANKACCTFROM>",
    `<BANKTRANLIST><DTSTART>${inicio}<DTEND>${fim}`,
    ...linhas.map((l) => `<STMTTRN><TRNTYPE>${l.valor.startsWith("-") ? "DEBIT" : "CREDIT"}<DTPOSTED>${l.data}000000[-3:BRT]<TRNAMT>${l.valor}<FITID>${l.fitid}<MEMO>${l.memo}</STMTTRN>`),
    `</BANKTRANLIST><LEDGERBAL><BALAMT>${saldo}<DTASOF>${fim}</LEDGERBAL></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>`,
  ].join("\n");
}
