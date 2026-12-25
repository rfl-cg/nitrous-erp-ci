// Regra `locators-comuns` do corredor de roteiros (TEST-84): três trechos que os specs escreviam cada um por si moram em helpers:
//   - a gaveta do menu (`getByRole("dialog", { name: "Menu de navegação" })`) em e2e/tests/helpers/navegacao.ts → `gavetaDoMenu(page)` (eram 3 `const gaveta` e 3 buscas inline);
//   - o indicador do assistente (`getByTestId("assistente-passo")`) em e2e/tests/helpers/campos.ts → `passoDoAssistente(page)` (eram 3 `const passo` e 9 buscas inline);
//   - o destinatário fiscal fictício (`indicador_ie: 1, ie: "111222333"` com o endereço da Avenida Paulista) em e2e/tests/helpers/destinatario.ts → `destinatarioFiscal(nome, documento?, endereco?)` (eram 10 specs).
// Reprova, fora dos três helpers, `name: "Menu de navegação"`, `getByTestId("assistente-passo")` e o literal `indicador_ie: 1, ie: "111222333"` (aspas ou crase; comentário não conta; uma vez por linha e por trecho).
// Exceção: `// roteiro:locators-comuns:ok motivo` na linha ou na de cima, p. ex. o spec que testa o próprio rótulo da gaveta ou um destinatário com outro IE.
import { tira } from "../varredor.mjs";

export const nome = "locators-comuns";
export const liberacao = /\/\/\s*roteiro:locators-comuns:ok[ \t]+\S/;
export const donos = ["e2e/tests/helpers/navegacao.ts", "e2e/tests/helpers/campos.ts", "e2e/tests/helpers/destinatario.ts"];
export const orientacao = "Use gavetaDoMenu(page) de ./helpers/navegacao, passoDoAssistente(page) de ./helpers/campos e destinatarioFiscal(nome) de ./helpers/destinatario; a busca e o objeto só moram lá.";

const TRECHOS = [
  /\bname:\s*["'`]Menu de navegação["'`]/,
  /\bgetByTestId\(\s*["'`]assistente-passo["'`]\s*\)/,
  /\bindicador_ie:\s*1\s*,\s*ie:\s*["'`]111222333["'`]/,
];

/** Achados: um dos três trechos fora dos helpers (uma vez por linha): [{ linha, trecho }]. */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const achados = [];
  tira(fonte).split("\n").forEach((l, i) => {
    if (TRECHOS.some((r) => r.test(l))) achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  });
  return achados;
}
