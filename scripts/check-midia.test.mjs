// Testa o scripts/check-midia.mjs com código sintético bom e ruim. Rode: node --test scripts/check-midia.test.mjs
import assert from "node:assert/strict";
import test from "node:test";
import { achar } from "./check-midia.mjs";

test("código bom passa: usa o helper ou só comenta", () => {
  assert.deepEqual(achar(`import { reduzMovimento, vibrar } from "../lib/midia";\nif (reduzMovimento()) vibrar("ok");`), []);
  assert.deepEqual(achar(`// window.matchMedia("(pointer: fine)")\nconst a = 1;`), []);
  assert.deepEqual(achar(`/* navigator.vibrate(8) */ const a = 1;`), []);
});

test("caso plantado: matchMedia e vibrate à mão reprovam, com a linha certa", () => {
  assert.deepEqual(achar(`const a = 1;\nconst r = window.matchMedia("(prefers-reduced-motion: reduce)").matches;`), [2]);
  assert.deepEqual(achar(`const r = matchMedia("(pointer: coarse)").matches;`), [1]);
  assert.deepEqual(achar(`const r = typeof matchMedia === "function" && matchMedia(q).matches;`), [1]);
  assert.deepEqual(achar(`const m = window.matchMedia;`), [1]);
  assert.deepEqual(achar(`navigator.vibrate?.(8);`), [1]);
  assert.deepEqual(achar(`navigator?.vibrate([60, 50, 60]);`), [1]);
});
