import assert from "node:assert/strict";
import test from "node:test";
import { arquivosEntregues, teclaAbreSeletor } from "../src/lib/area-de-soltar.ts";

// DUP-241: as decisões puras da área de soltar arquivo (tecla que abre o seletor; quantos arquivos entrega).

test("Enter e espaço abrem o seletor; as outras teclas não", () => {
  assert.equal(teclaAbreSeletor("Enter"), true);
  assert.equal(teclaAbreSeletor(" "), true);
  assert.equal(teclaAbreSeletor("Spacebar"), true);
  for (const t of ["Tab", "Escape", "a", "ArrowDown", ""]) assert.equal(teclaAbreSeletor(t), false, t);
});

test("desabilitada, nenhuma tecla abre o seletor", () => {
  assert.equal(teclaAbreSeletor("Enter", true), false);
  assert.equal(teclaAbreSeletor(" ", true), false);
});

test("sem múltiplos, entrega só o primeiro arquivo", () => {
  assert.deepEqual(arquivosEntregues(["a", "b", "c"]), ["a"]);
  assert.deepEqual(arquivosEntregues(["a", "b"], false), ["a"]);
});

test("com múltiplos, entrega todos, na ordem", () => {
  assert.deepEqual(arquivosEntregues(["a", "b", "c"], true), ["a", "b", "c"]);
});

test("lista vazia, nula ou indefinida entrega []", () => {
  for (const multiplo of [false, true]) {
    assert.deepEqual(arquivosEntregues([], multiplo), []);
    assert.deepEqual(arquivosEntregues(null, multiplo), []);
    assert.deepEqual(arquivosEntregues(undefined, multiplo), []);
  }
});

test("aceita um objeto parecido com FileList (length + índices)", () => {
  const lista = { 0: "x", 1: "y", length: 2 };
  assert.deepEqual(arquivosEntregues(lista, true), ["x", "y"]);
  assert.deepEqual(arquivosEntregues(lista), ["x"]);
});
