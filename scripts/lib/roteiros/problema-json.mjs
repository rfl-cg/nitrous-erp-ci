// Regra `problema-json` do corredor de roteiros (TEST-78): a resposta de erro da API (RFC 9457, `application/problem+json`) que um spec simula mora em
// e2e/tests/helpers/falhar-rota.ts (`respostaProblema(status, title, opcoes)` para o `route.fulfill`; `falharEmOrdem` e `falharLista` para «as primeiras chamadas falham»).
// Eram 17 specs escrevendo à mão `route.fulfill({ status, contentType: "application/problem+json", body: JSON.stringify({ … }) })` e 2 maneiras de contar chamadas
// (`responderEmOrdem` no spec do contador, o `tentativas === 1` do `mobile-sessao-servidor-fora`). Reprova, fora do dono, o texto `application/problem+json` (comentário não conta).
// Exceção: `// roteiro:problema-json:ok motivo` na linha ou na de cima, para o spec que **testa** o cabeçalho (confere o `content-type` da resposta, ou cria a resposta sem passar por `route.fulfill`).
import { tira } from "../varredor.mjs";

export const nome = "problema-json";
export const liberacao = /\/\/\s*roteiro:problema-json:ok[ \t]+\S/;
export const donos = ["e2e/tests/helpers/falhar-rota.ts"];
export const orientacao = "Use `route.fulfill(respostaProblema(status, title, { type?, detail?, errors?, headers? }))` de ./helpers/falhar-rota; para «as N primeiras chamadas falham» ou «a N-ésima recebe tal resposta», falharEmOrdem / falharLista do mesmo helper.";

const PROBLEMA = /application\/problem\+json/;

/** Achados: o tipo de conteúdo do problema escrito à mão (uma vez por linha): [{ linha, trecho }]. */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const achados = [];
  tira(fonte).split("\n").forEach((l, i) => {
    if (PROBLEMA.test(l)) achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  });
  return achados;
}
