import assert from "node:assert/strict";
import test from "node:test";
import { alternativasDoAparelho, procurarAlternativa, saldoVendavel } from "../src/pages/campo/alternativas-regras.ts";

const item = (id, nome, estoque, extra = {}) => ({ id, nome, codigo: `C${id}`, unidade: "UN", estoque, tipo: "produto", variacoes: [], precos: [{ padrao: true, valor: "9.90" }], ...extra });
const todos = [
  item("a", "Lavanda", "5", { validades: [{ validade: "2030-01-10", saldo: "5" }], alternativas: [{ item_id: "b" }, { item_id: "c", observacao: "igual" }, { item_id: "v1" }, { item_id: "fora" }] }),
  item("b", "Limão", "1"),
  item("c", "Neutro", "8"),
  item("p", "Rosas", "3", { possui_variacoes: true, variacoes: [{ item_id: "v1", variacao: "500 ml", codigo: "R5", estoque: "3", precos: [], validades: [{ validade: "2030-01-01", saldo: "3" }] }] }),
];

test("saldo vendável desconta só o lote vencido antes de hoje", () => {
  assert.equal(saldoVendavel(todos[0], "2030-01-10"), 5);
  assert.equal(saldoVendavel(todos[0], "2030-01-11"), 0);
  assert.equal(saldoVendavel(item("x", "X", "0.3", { validades: [{ validade: "2000-01-01", saldo: "0.1" }] }), "2030-01-01"), 0.2);
});

test("sem sinal: só o que o catálogo do aparelho tem, com saldo que não venceu, quem cobre primeiro", () => {
  assert.equal(alternativasDoAparelho(todos, "a", 2, "2029-12-31", "l").falta, false);
  const r = alternativasDoAparelho(todos, "a", 2, "2029-12-31", "l").alternativas;
  assert.deepEqual(r.map((a) => [a.alternativo_id, a.cobre_quantidade]), [["c", true], ["v1", true], ["b", false]]);
  const depois = alternativasDoAparelho(todos, "a", 2, "2030-01-11", "l");
  assert.equal(depois.falta, true);
  assert.deepEqual(depois.alternativas.map((a) => a.alternativo_id), ["c", "b"]); // o de Rosas venceu; «fora» não está no catálogo
  assert.equal(depois.alternativas[0].observacao, "igual");
  assert.equal(depois.alternativas[0].preco, "9.90");
});

test("«Ver» acha pelo id: no aparelho sem ir ao servidor; sem ele, além das 100 primeiras casadas", async () => {
  const muitos = Array.from({ length: 1100 }, (_, n) => item(`m${n}`, `Item ${n}`, "1"));
  const nunca = () => assert.fail("não devia consultar o servidor");
  assert.equal((await procurarAlternativa(muitos, nunca, "m1050")).item.id, "m1050");
  const paginas = [];
  const buscar = async (page) => (paginas.push(page), { items: muitos.slice((page - 1) * 500, page * 500), total: muitos.length, per_page: 500 });
  assert.equal((await procurarAlternativa([], buscar, "m1050")).item.id, "m1050");
  assert.deepEqual(paginas, [1, 2, 3]);
  assert.equal(await procurarAlternativa([], buscar, "fora"), undefined);
});

test("o produto com variações desconta o vencido de cada uma", () => {
  assert.equal(saldoVendavel(item("p", "P", "8", { variacoes: [{ item_id: "v", validades: [{ validade: "2000-01-01", saldo: "3" }] }] }), "2030-01-01"), 5);
});
