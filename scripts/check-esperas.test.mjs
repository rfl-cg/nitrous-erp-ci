// Testa o scripts/check-esperas.mjs com código sintético bom e ruim. Rode: node --test scripts/check-esperas.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { analisar } from "./check-esperas.mjs";

test("espera por condição passa", () => {
  assert.deepEqual(analisar(`await expect(page.getByRole("button")).toBeVisible();\nawait page.waitForResponse("/v1/x");`), []);
});

test("espera fixa reprova, com a linha certa", () => {
  const a = analisar("const a = 1;\nawait page.waitForTimeout(100);");
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
  assert.match(a[0].trecho, /waitForTimeout\(100\)/);
});

test("comentário e texto não contam", () => {
  assert.deepEqual(analisar(`// await page.waitForTimeout(100);\nconst a = 1;`), []);
  assert.deepEqual(analisar(`/* page.waitForTimeout(5) */ const a = 1;`), []);
  assert.deepEqual(analisar(`const aviso = "não use page.waitForTimeout(100)";`), []);
  assert.deepEqual(analisar("const aviso = `page.waitForTimeout(${n})`;"), []);
});

test("chamada com quebra de linha também reprova (a do ponto e a do parêntese)", () => {
  const a = analisar("await page\n  .waitForTimeout(\n    500,\n  );");
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
  assert.equal(analisar("await page.\n  waitForTimeout(1);").length, 1);
});

test("duas esperas na mesma linha contam uma vez por linha; em linhas diferentes, duas", () => {
  assert.equal(analisar("await page.waitForTimeout(1); await page.waitForTimeout(2);").length, 1);
  assert.equal(analisar("await page.waitForTimeout(1);\nawait page.waitForTimeout(2);").length, 2);
});

// TEST-35: esperar a rede «ociosa» e engolir o estouro da espera de carga.
const tipos = (fonte) => analisar(fonte).map((a) => a.tipo);

test('waitForLoadState("networkidle") reprova, com a linha certa, em qualquer aspa e com opções', () => {
  const a = analisar('const a = 1;\nawait page.waitForLoadState("networkidle");');
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
  assert.equal(a[0].tipo, "networkidle");
  assert.deepEqual(tipos("await page.waitForLoadState('networkidle');"), ["networkidle"]);
  assert.deepEqual(tipos("await page.waitForLoadState(`networkidle`);"), ["networkidle"]);
  assert.deepEqual(tipos('await page.waitForLoadState("networkidle", { timeout: 5000 });'), ["networkidle"]);
  assert.deepEqual(tipos('await page\n  .waitForLoadState(\n    "networkidle",\n  );'), ["networkidle"]);
});

test("networkidle com .catch mudo conta como networkidle (uma vez)", () => {
  assert.deepEqual(tipos('await page.waitForLoadState("networkidle").catch(() => {});'), ["networkidle"]);
  assert.deepEqual(tipos('await page.waitForLoadState("networkidle").catch(() => undefined);'), ["networkidle"]);
});

test('load e domcontentloaded sem .catch passam; com .catch reprovam', () => {
  assert.deepEqual(analisar('await page.waitForLoadState("load");\nawait page.waitForLoadState("domcontentloaded");\nawait page.waitForLoadState();'), []);
  assert.deepEqual(tipos('await page.waitForLoadState("load").catch(() => {});'), ["catch-mudo"]);
  assert.deepEqual(tipos("await page.waitForLoadState('domcontentloaded').catch(() => undefined);"), ["catch-mudo"]);
  assert.deepEqual(tipos('await page.waitForLoadState("load", { timeout: 1000 }).catch(() => {});'), ["catch-mudo"]);
  assert.deepEqual(tipos("await page.waitForLoadState().catch(() => {});"), ["catch-mudo"]);
});

test("networkidle em comentário ou em texto não conta", () => {
  assert.deepEqual(analisar('// await page.waitForLoadState("networkidle");\nconst a = 1;'), []);
  assert.deepEqual(analisar('/* page.waitForLoadState("networkidle") */ const a = 1;'), []);
  assert.deepEqual(analisar(`const aviso = 'não use page.waitForLoadState("networkidle")';`), []);
  assert.deepEqual(analisar("const aviso = `page.waitForLoadState('networkidle')`;"), []);
  assert.deepEqual(analisar("await page.waitForLoadState(estado);"), []); // argumento que não é texto: fora do alcance
});

test("os tipos convivem no mesmo arquivo, em ordem de linha", () => {
  const a = analisar('await page.waitForTimeout(10);\nawait page.waitForLoadState("networkidle");\nawait page.waitForLoadState("load").catch(() => {});');
  assert.deepEqual(a.map((x) => [x.linha, x.tipo]), [[1, "fixa"], [2, "networkidle"], [3, "catch-mudo"]]);
});
