import assert from "node:assert/strict";
import test from "node:test";
import { agrupar, inicial, somar } from "../src/ui/celular/grupos.ts"; // ".ts" explícito: o Node 24 carrega o TypeScript direto.

const contas = [
  { id: "1", dia: "2025-03-12", valor: "0.10" },
  { id: "2", dia: "2025-03-12", valor: "0.20" },
  { id: "3", dia: "2025-03-11", valor: 1234567.89 },
  { id: "4", dia: "2025-03-10", valor: "5" },
];
const opcoes = { chaveDe: (c) => c.dia, tituloDe: (dia) => `dia ${dia}`, valorDe: (c) => c.valor };

test("agrupa na ordem em que a lista veio, com o total de cada grupo em centavos", () => {
  const g = agrupar(contas, opcoes);
  assert.deepEqual(g.map((x) => [x.chave, x.titulo, x.total, x.itens.map((c) => c.id)]), [
    ["2025-03-12", "dia 2025-03-12", 0.3, ["1", "2"]],
    ["2025-03-11", "dia 2025-03-11", 1234567.89, ["3"]],
    ["2025-03-10", "dia 2025-03-10", 5, ["4"]],
  ]);
});

test("com mais páginas, o grupo que ainda pode receber linhas fica sem total", () => {
  const g = agrupar(contas, { ...opcoes, incompleto: true });
  assert.deepEqual(g.map((x) => x.total), [0.3, 1234567.89, undefined]);
  assert.equal("total" in g[2], false);
});

test("sem valor não há total; lista vazia não tem grupos", () => {
  assert.equal("total" in agrupar(contas, { ...opcoes, valorDe: undefined })[0], false);
  assert.deepEqual(agrupar([], { ...opcoes, incompleto: true }), []);
});

test("a mesma chave fora de ordem cai no mesmo grupo", () => {
  const g = agrupar([contas[0], contas[2], contas[1]], opcoes);
  assert.deepEqual(g.map((x) => x.itens.length), [2, 1]);
});

test("soma ignora o que não é número", () => {
  assert.equal(somar([{ v: "x" }, { v: "1.5" }, { v: "" }], (i) => i.v), 1.5);
});

test("inicial para a lista em ordem de agenda", () => {
  assert.equal(inicial("  Álvaro"), "A");
  assert.equal(inicial("érica"), "E");
  assert.equal(inicial("3 Irmãos"), "#");
  assert.equal(inicial(""), "#");
});
