// Regra `totp-sair` do corredor de roteiros (TEST-80): o código TOTP e a saída da conta moram nos helpers dos E2E.
// - `createHmac("sha1"` (o TOTP RFC 6238 escrito à mão, com o decodificador base32 de novo) só mora em e2e/tests/helpers/totp.ts
//   (`codigoTOTP`, `codigoTOTPNoPasso`, `proximoCodigoTOTP`: este guarda os passos já usados por segredo).
// - `getByTestId("gaveta-sair")` (a sequência «menu da gaveta → sair» do toque) só mora em e2e/tests/helpers/navegacao.ts (`sairDaConta(page, toque)`).
// Antes eram 2 specs com o TOTP copiado, 2 com `proximoCodigo`, 2 com `sair` e 2 com `conferir` idênticos, mais 3 «menu da conta → sair» soltos.
// Reprova, fora dos donos, as duas formas acima (aspas simples, duplas ou crase; comentário não conta; uma vez por linha).
// Exceção: `// roteiro:totp-sair:ok motivo` na linha ou na de cima, para o spec que **testa** a gaveta e precisa do clique cru.
import { tira } from "../varredor.mjs";

export const nome = "totp-sair";
export const liberacao = /\/\/\s*roteiro:totp-sair:ok[ \t]+\S/;
export const donos = ["e2e/tests/helpers/totp.ts", "e2e/tests/helpers/navegacao.ts"];
export const orientacao = "Use `codigoTOTP` / `proximoCodigoTOTP(page, segredo)` de ./helpers/totp e `sairDaConta(page, toque)` de ./helpers/navegacao; o HMAC do TOTP e o clique em gaveta-sair moram só lá.";

const HMAC = /\bcreateHmac\s*\(\s*["'`]sha1["'`]/;
const GAVETA_SAIR = /\bgetByTestId\s*\(\s*["'`]gaveta-sair["'`]\s*\)/;

/** Achados: o TOTP escrito à mão (`createHmac("sha1"`) e o clique em `gaveta-sair` fora dos donos (uma vez por linha): [{ linha, trecho }]. */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const achados = [];
  tira(fonte).split("\n").forEach((l, i) => {
    if (HMAC.test(l) || GAVETA_SAIR.test(l)) achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  });
  return achados;
}
