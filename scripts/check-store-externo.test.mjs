import assert from "node:assert/strict";
import test from "node:test";
import { achar } from "./check-store-externo.mjs";

test("achar: pega ouvintes à mão; ignora comentário e outros nomes", () => {
  assert.deepEqual(achar("const ouvintes = new Set<() => void>();"), [1]);
  assert.deepEqual(achar("a\nconst ouvintesResultados = new Set();\nuseSyncExternalStore(a, b)"), [2]);
  assert.deepEqual(achar("// const ouvintes = new Set();\n/* const ouvintes = new Set(); */"), []);
  assert.deepEqual(achar("const listeners = new Set<() => void>();"), [1]);
  assert.deepEqual(achar("const aoApagar = new Set<() => void>();"), [1]);
  assert.deepEqual(achar("const aoMudar: Set<() => void> = new Set();"), [1]);
  assert.deepEqual(achar("const ids = new Set<string>();\nconst aoVivo = 1;\nconst selecionados = new Set();"), []);
  assert.deepEqual(achar("const vistos = new Set<string>();"), []);
});
