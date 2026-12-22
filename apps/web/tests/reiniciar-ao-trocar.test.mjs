import assert from "node:assert/strict";
import test from "node:test";
import { depsDaChave } from "../src/lib/useReiniciarAoTrocar.ts";

// DUP-242: a chave do reinício vira as dependências do efeito (um valor só ou uma lista, parte a parte).
test("depsDaChave: valor único vira lista de um item", () => {
  assert.deepEqual(depsDaChave("clientes"), ["clientes"]);
  assert.deepEqual(depsDaChave(true), [true]);
  assert.deepEqual(depsDaChave(undefined), [undefined]);
  assert.deepEqual(depsDaChave(null), [null]);
});

test("depsDaChave: a lista segue como está, na mesma ordem", () => {
  const chave = ["abertas", "", "c1", undefined];
  assert.deepEqual(depsDaChave(chave), chave);
});

test("depsDaChave: lista recriada com as mesmas partes compara igual parte a parte", () => {
  const a = depsDaChave(["x", 1]);
  const b = depsDaChave(["x", 1]);
  assert.equal(a.length, b.length);
  assert.ok(a.every((v, i) => Object.is(v, b[i])));
});
