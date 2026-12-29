// Testa o scripts/check-id.mjs com código sintético bom e ruim. Rode: node --test scripts/check-id.test.mjs
import assert from "node:assert/strict";
import test from "node:test";
import { achar } from "./check-id.mjs";

test("código bom passa: usa o helper ou só comenta", () => {
  assert.deepEqual(achar(`import { novoId } from "../lib/id";\nconst id = novoId();`), []);
  assert.deepEqual(achar(`// crypto.randomUUID()\nconst a = 1;`), []);
  assert.deepEqual(achar(`/* Math.random().toString(36) */ const a = Math.random() * 10;`), []);
  assert.deepEqual(achar(`const n = (5).toString(36);`), []);
});

test("caso plantado: crypto.randomUUID e Math.random().toString(36) à mão reprovam, com a linha certa", () => {
  assert.deepEqual(achar(`const a = 1;\nconst id = crypto.randomUUID();`), [2]);
  assert.deepEqual(achar(`const id = globalThis.crypto.randomUUID().replaceAll("-", "");`), [1]);
  assert.deepEqual(achar(`const id = window.crypto?.randomUUID();`), [1]);
  assert.deepEqual(achar("const k = `carga-${crypto.randomUUID()}`;"), [1]);
  assert.deepEqual(achar(`const chave = () => Math.random().toString(36).slice(2);`), [1]);
  assert.deepEqual(achar(`const c = Math.random()\n  .toString(36);`), []); // limite documentado: o padrão é por linha
});
