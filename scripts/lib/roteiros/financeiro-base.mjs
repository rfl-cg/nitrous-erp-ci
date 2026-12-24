// Regra `financeiro-base` do corredor de roteiros (TEST-63): a preparação do Financeiro pela API (o plano de contas padrão, a forma «Boleto» e a conta bancária) mora em
// e2e/tests/helpers/financeiro-api.ts (`planoDeContas`, `formaDePagamento`, `contaBancaria`). Escrever a busca à mão num spec reprova:
// eram 35 specs com `plano.find((p) => p.codigo === "2.1.1")`, `formas.find((f) => f.tipo === "boleto")` e `contas[0].id`; se o código
// do plano padrão, o tipo da forma ou o formato da lista de contas mudar, mudava em 35 arquivos.
// Reprovam (fora de helpers/): (a) `codigo === "1.1.1" | "2.1.1" | "1.1.16"`; (b) `tipo === "boleto"`; (c) a primeira conta da lista, seja
// `contas[0].id`, `contas.items[0].id`, `(contas.items ?? contas)[0].id` ou `(await get("/financeiro/contas-bancarias"))…[0]` (o `contas[0].id` só conta no
// arquivo que lê `/financeiro/contas-bancarias`: lista de lançamentos também se chama `contas`). Ler o saldo (`contas.items[0].saldo`) não conta.
// O que não dá para trocar (o spec testa a própria lista de planos ou de formas, ou usa outro código do plano) leva
// `// roteiro:financeiro-base:ok motivo` na linha ou na de cima (o corredor lê o marcador; sem motivo não vale).
// Limite: só a forma escrita acima é pega; `p.codigo == "2.1.1"` (dois iguais), o código numa constante e `find(porCodigo("2.1.1"))` passam.
import { tira } from "../varredor.mjs";

export const nome = "financeiro-base";
export const liberacao = /\/\/\s*roteiro:financeiro-base:ok[ \t]+\S/;
export const donos = ["e2e/tests/helpers/financeiro-api.ts"];
export const orientacao = "Use planoDeContas(api, \"receita\" | \"despesa\" | \"tributos\"), formaDePagamento(api, tipo) e contaBancaria(api) de ./helpers/financeiro-api.";

const PADROES = [
  { re: /\bcodigo\s*===\s*["'](?:1\.1\.1|2\.1\.1|1\.1\.16)["']/ },
  { re: /\btipo\s*===\s*["']boleto["']/ },
  { re: /\bcontas(?:\.items|\)|\s+\?\?\s+contas\))*\s*\[0\]\s*!?\s*\.id\b/, soSeLeContas: true },
  { re: /\/financeiro\/contas-bancarias["']\s*\)\s*\)?(?:\.items)?(?:\s+as\s+[^)\n;]+)?\)?\s*\[0\]/ },
];

/** Achados: a busca à mão do plano padrão, da forma «boleto» e da primeira conta: [{ linha, trecho }] (uma vez por linha). */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const linhas = tira(fonte).split("\n");
  const leContas = linhas.some((l) => /\/financeiro\/contas-bancarias["']/.test(l));
  const achados = [];
  linhas.forEach((l, i) => {
    if (PADROES.some(({ re, soSeLeContas }) => (!soSeLeContas || leContas) && re.test(l))) achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  });
  return achados;
}
