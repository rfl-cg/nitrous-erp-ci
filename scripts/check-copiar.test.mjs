// Testa o scripts/check-copiar.mjs com código sintético bom e ruim. Rode: node --test scripts/check-copiar.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { analisar } from "./check-copiar.mjs";

test("código bom passa: usa o helper ou só comenta", () => {
  assert.deepEqual(analisar(`const ok = await copiarTexto(url);`), []);
  assert.deepEqual(analisar(`// navigator.clipboard.writeText(x)\nconst a = 1;`), []);
  assert.deepEqual(analisar(`/* clipboard.writeText */ const a = 1;`), []);
  assert.deepEqual(analisar(`await navigator.clipboard.readText();`), []);
});

test("chamada direta reprova, com a linha certa", () => {
  const a = analisar("const a = 1;\nawait navigator.clipboard.writeText(url);");
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
  assert.equal(analisar(`navigator.clipboard?.writeText(t);`).length, 1);
  assert.equal(analisar(`const { clipboard } = navigator; clipboard.writeText(t);`).length, 1);
});
