// Testa o scripts/check-whatsapp.mjs com código sintético bom e ruim. Rode: node --test scripts/check-whatsapp.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { analisar } from "./check-whatsapp.mjs";

test("código bom passa: usa o helper ou só comenta", () => {
  assert.deepEqual(analisar(`const h = linkWhatsApp(tel, texto);`), []);
  assert.deepEqual(analisar(`// https://wa.me/55\nconst a = 1;`), []);
  assert.deepEqual(analisar(`/* wa.me */ const a = 1;`), []);
});

test("montagem à mão reprova, com a linha certa", () => {
  const a = analisar("const a = 1;\nconst u = `https://wa.me/${n}?text=${t}`;");
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
  assert.equal(analisar(`window.open("https://api.whatsapp.com/send?phone=1");`).length, 1);
  assert.equal(analisar(`const u = "https://web.whatsapp.com/send?phone=1";`).length, 1);
});
