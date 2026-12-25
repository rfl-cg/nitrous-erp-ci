// Regra `config-fiscal` do corredor de roteiros (TEST-74): o corpo da configuração fiscal da loja (`PUT /v1/fiscal/config`) nasce em
// e2e/tests/helpers/nfse.ts (`configFiscal`, com `enderecoFiscal` e `enderecoFiscalBA`). Eram 21 specs com o objeto inteiro escrito à mão (razão, CNPJ, IE, CNAE,
// endereço, `nfe`, `nfce`, `xml_autorizados`), com 4 variações só: `crt`, o texto da NF-e, o CNPJ e o endereço da Bahia. Se a API passasse a exigir um campo
// novo, cada cópia falhava longe do motivo. Reprova, fora do dono, o endereço `logradouro: "Rua do Comércio"` escrito à mão (comentário não conta).
// Exceção: `// roteiro:config-fiscal:ok motivo` na linha ou na de cima, onde o spec precisa de um corpo que o helper não monta.
import { tira } from "../varredor.mjs";

export const nome = "config-fiscal";
export const liberacao = /\/\/\s*roteiro:config-fiscal:ok[ \t]+\S/;
export const donos = ["e2e/tests/helpers/nfse.ts"];
export const orientacao = "Use configFiscal(razao, fantasia, cnpj?, { crt?, infoNfe?, endereco?, telefone?, email? }) de ./helpers/nfse (e enderecoFiscal / enderecoFiscalBA para só o endereço); o campo extra de um spec (csc, ibscbs_modo) entra por espalhamento no chamador.";

const LITERAL = /\blogradouro\s*:\s*["'`]Rua do Comércio["'`]/;

/** Achados: o logradouro da loja de teste escrito à mão (uma vez por linha): [{ linha, trecho }]. */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const achados = [];
  tira(fonte).split("\n").forEach((l, i) => {
    if (LITERAL.test(l)) achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  });
  return achados;
}
