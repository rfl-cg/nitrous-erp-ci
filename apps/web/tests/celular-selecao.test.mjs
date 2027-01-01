import assert from "node:assert/strict";
import test from "node:test";
import { SEM_SELECAO, alternar, alternarTodos, entrar } from "../src/ui/celular/selecao.ts"; // ".ts" explícito: o Node 24 carrega o TypeScript direto.

test("entra na seleção vazia ou já com a linha segurada", () => {
  assert.equal(SEM_SELECAO.ativa, false);
  assert.deepEqual([...entrar().marcados], []);
  assert.deepEqual([...entrar("7").marcados], ["7"]);
});

test("desmarcar o último não sai do modo, e o estado anterior não muda", () => {
  const um = entrar("7");
  const nenhum = alternar(um, "7");
  assert.equal(nenhum.ativa, true);
  assert.deepEqual([...nenhum.marcados], []);
  assert.deepEqual([...um.marcados], ["7"]);
});

test("selecionar todas marca as carregadas; tocar de novo desmarca", () => {
  const todas = alternarTodos(entrar("1"), ["1", "2", "3"]);
  assert.equal(todas.marcados.size, 3);
  assert.equal(alternarTodos(todas, ["1", "2", "3"]).marcados.size, 0);
  assert.equal(alternarTodos(entrar(), []).marcados.size, 0);
});
