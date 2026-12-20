// Regra `mailpit` do corredor de roteiros (TEST-82): a chamada à API do Mailpit (`/api/v1/search` e `/api/v1/message/{id}`) mora só em e2e/tests/helpers/mailpit.ts
// (`emailsPara`, `mensagemDoEmail`, `textoDoEmail`, `esperarSemEmail`). Eram 4 specs (`mobile-config-email`, `mobile-danfe-pdf`, `mobile-nfse-email`, `mobile-relatorios-agendados`)
// montando a mesma busca (com o `encodeURIComponent` à mão) ou lendo a mensagem inteira com um `request.get` próprio, ao lado do helper que 14 outros specs já usavam.
// Reprova, fora do dono, `api/v1/search` e `api/v1/message` (o texto da URL, em aspas ou crase; comentário não conta; uma vez por linha). A URL do servidor (`MAILPIT_URL`) já é da regra `ambiente`.
// Exceção: `// roteiro:mailpit:ok motivo` na linha ou na de cima, para o spec que **testa** o próprio Mailpit.
import { tira } from "../varredor.mjs";

export const nome = "mailpit";
export const liberacao = /\/\/\s*roteiro:mailpit:ok[ \t]+\S/;
export const donos = ["e2e/tests/helpers/mailpit.ts"];
export const orientacao = "Use `emailsPara(request, para)`, `mensagemDoEmail(request, id)` ou `textoDoEmail(request, id)` de ./helpers/mailpit; a chamada à API do Mailpit só mora lá.";

const CHAMADA = /\bapi\/v1\/(?:search|message)\b/;

/** Achados: a chamada à busca ou à leitura de mensagem do Mailpit fora do helper (uma vez por linha): [{ linha, trecho }]. */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const achados = [];
  tira(fonte).split("\n").forEach((l, i) => {
    if (CHAMADA.test(l)) achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  });
  return achados;
}
