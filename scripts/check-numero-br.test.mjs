// Testa o scripts/check-numero-br.mjs com código sintético bom e ruim. Rode: node --test scripts/check-numero-br.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { analisar } from "./check-numero-br.mjs";

test("código bom passa: usa o helper, só comenta ou só tira o ponto", () => {
  assert.deepEqual(analisar(`const n = parseNum(s);`), []);
  assert.deepEqual(analisar(`// s.replace(/\\./g, "").replace(",", ".")\nconst a = 1;`), []);
  assert.deepEqual(analisar(`const q = s.replace(/\\./g, "");`), []);
  assert.deepEqual(analisar(`const q = s.replace(",", "");`), []);
  assert.deepEqual(analisar(`const dec = decimalApi;`), []);
});

test("função local que tira o milhar e troca a vírgula reprova, com a linha certa", () => {
  const a = analisar(`const a = 1;\nconst dec = (s: string) => s.replace(/\\./g, "").replace(",", ".");`);
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
  assert.equal(analisar(`if (s.includes(",")) s = s.replaceAll(".", "").replace(",", ".");`).length, 1);
  assert.equal(analisar(`x.replace( /\\./g , "" ).replace( "," , "." )`).length, 1);
});

test("ROB-16: trocar a vírgula por ponto à mão reprova, mesmo sem tirar o milhar", () => {
  assert.equal(analisar(`const dec = (s: string) => s.replace(",", ".");`).length, 1);
  assert.equal(analisar(`valor: edit.valor.replace( "," , "." ) || undefined,`).length, 1);
  assert.equal(analisar(`const x = s.replaceAll(",", ".");`).length, 1);
  assert.deepEqual(analisar(`// s.replace(",", ".")\nconst a = 1;`), []);
});
