// Regra `senha` do corredor de roteiros (TEST-68): a senha padrão dos E2E mora em e2e/tests/helpers/empresa.ts (`export const SENHA`), que também é o padrão de
// `cadastrarEmpresa`, `entrar` e `apiLogada`. Eram mais de 130 specs com o `const SENHA = "senha-e2e-123"` escrito de novo, 13 com `const senha` em minúsculas e
// 46 literais soltos no `post("/v1/auth/login", …)`: se a senha de teste mudasse (a API valida o tamanho e a composição), o spec esquecido logava com a antiga e
// falhava longe do motivo. Reprova, fora do dono, o texto `"senha-e2e-123"` (qualquer aspas; comentário não conta).
// Exceção: `// roteiro:senha:ok motivo` na linha ou na de cima, onde o spec usa de propósito outra senha ao lado da padrão (teste da regra de senha da API).
import { tira } from "../varredor.mjs";

export const nome = "senha";
export const liberacao = /\/\/\s*roteiro:senha:ok[ \t]+\S/;
export const donos = ["e2e/tests/helpers/empresa.ts"];
export const orientacao = "Use `import { SENHA } from \"./helpers/empresa\"`; o literal senha-e2e-123 só mora lá.";

const LITERAL = /["'`]senha-e2e-123["'`]/;

/** Achados: o literal da senha padrão escrito à mão (declaração ou uso solto): [{ linha, trecho }] (uma vez por linha). */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const achados = [];
  tira(fonte).split("\n").forEach((l, i) => {
    if (LITERAL.test(l)) achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  });
  return achados;
}
