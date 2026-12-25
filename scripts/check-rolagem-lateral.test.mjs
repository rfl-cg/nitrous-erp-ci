// Testa o scripts/check-rolagem-lateral.mjs com código sintético bom e ruim. Rode: node --test scripts/check-rolagem-lateral.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { analisar } from "./check-rolagem-lateral.mjs";

test("usar o helper importado passa", () => {
  assert.deepEqual(analisar(`import { semRolagemLateral } from "./helpers/layout";\nawait semRolagemLateral(page);`), []);
  assert.deepEqual(analisar(`await semRolagemLateralTolerante(page, { corpo: false });`), []);
  assert.deepEqual(analisar(`// const semRolagemLateral = 1\nconst a = 1;`), []);
});

test("as cinco formas antigas de definir reprovam, com a linha", () => {
  assert.deepEqual(analisar(`const a = 1;\nconst semRolagemLateral = (page: Page) => page.evaluate(() => 1);`).map((x) => x.linha), [2]);
  assert.equal(analisar(`async function semRolagemLateral(page: Page) {}`).length, 1);
  assert.equal(analisar(`function semRolagemLateral(page: Page) {}`).length, 1);
  assert.equal(analisar(`  const semRolagemLateral = async () => expect.poll(() => 1).toBeLessThanOrEqual(0);`).length, 1);
  assert.equal(analisar(`let semRolagemLateralTolerante = f;`).length, 1);
});

test("a medida da página escrita à mão reprova, a de um elemento não", () => {
  const med = (c) => analisar(c).filter((x) => x.tipo === "medida");
  assert.equal(med(`expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);`).length, 1);
  assert.equal(med(`const n = document.body.scrollWidth;`).length, 1);
  assert.deepEqual(med(`\n\nconst d = document.scrollingElement!.scrollWidth;`).map((x) => x.linha), [3]);
  assert.equal(med(`page.evaluate(() => { const d = document.documentElement; return d.scrollWidth; })`).length, 0); // limite documentado: alias do elemento escapa
  assert.equal(med(`el.scrollWidth <= el.clientWidth + 1`).length, 0);
  assert.equal(med(`modal.querySelector(".modal-body")!.scrollWidth`).length, 0);
  assert.equal(med(`// document.documentElement.scrollWidth\nconst a = 1;`).length, 0);
});

test("TEST-08c: verificador de layout copiado no spec reprova, o importado passa", () => {
  const ach = (c, tipo) => analisar(c).filter((x) => x.tipo === tipo);
  assert.equal(ach(`async function verificaLayout(p: Page, toque: boolean) {}`, "layout").length, 1);
  assert.equal(ach(`async function conferirLayout(page: Page, seletor: string) {}`, "layout").length, 1);
  assert.equal(ach(`const verificaLayoutAssistente = async () => 1;`, "layout").length, 1);
  assert.deepEqual(ach(`\nasync function conferirLayout(page) {}`, "layout").map((x) => x.linha), [2]);
  assert.equal(ach(`import { verificaLayout } from "./helpers/layout";\nawait verificaLayout(page, { formularios: true });`, "layout").length, 0);
  assert.equal(ach(`await verificaCaixaNaTela(page, ".mk-editor");`, "layout").length, 0);
  assert.equal(ach(`// async function verificaLayout() {}`, "layout").length, 0);
});

test("TEST-08c: captura em caminho absoluto reprova, outputPath e fotografar passam", () => {
  const ach = (c) => analisar(c).filter((x) => x.tipo === "captura");
  assert.equal(ach("await page.screenshot({ path: `E:/nitrous-cache/tmp/r09-${n}.png`, fullPage: true });").length, 1);
  assert.equal(ach(`await sheet.screenshot({ path: "C:\\temp\\a.png" });`).length, 1);
  assert.equal(ach("const pasta = 'E:/nitrous-cache/tmp';").length, 1);
  assert.equal(ach("await page.screenshot({ path: test.info().outputPath(`r09-${n}.png`), fullPage: true });").length, 0);
  assert.equal(ach(`await fotografar(page, "01-lista", info, "etq");`).length, 0);
  assert.equal(ach(`const openssl = process.platform === "win32" ? "C:/Program Files/Git/usr/bin/openssl.exe" : "openssl";`).length, 0);
});
