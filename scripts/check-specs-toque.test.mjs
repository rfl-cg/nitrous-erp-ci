// Testa o scripts/check-specs-toque.mjs com código sintético bom e ruim. Rode: node --test scripts/check-specs-toque.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { analisar, lerRegexToque } from "./check-specs-toque.mjs";

const re = lerRegexToque(`const toque = /(^|[\\\\/])(mobile-[^\\\\/]*|painel)\\.spec\\.ts$/;`);
const fora = "e2e/tests/precos.spec.ts";
const dentro = "e2e/tests/mobile-precos.spec.ts";

test("lê a regex do config de verdade e ela casa mobile-*", () => {
  const real = lerRegexToque(readFileSync(new URL("../e2e/playwright.config.ts", import.meta.url), "utf8"));
  assert.ok(real.test("e2e/tests/mobile-agenda.spec.ts") && real.test("e2e/tests/painel.spec.ts") && !real.test("e2e/tests/agenda.spec.ts"));
  assert.ok(!real.test("trem-mobile-final/e2e/tests/agenda.spec.ts"));
});

test("spec fora da regex com isMobile, hasTouch, semRolagemLateral ou perfil reprova, uma vez só", () => {
  for (const c of [`test("a", async ({ page, isMobile }) => {});`, `test.use({ hasTouch: true });`, `await semRolagemLateral(page);`, `import { perfil } from "./helpers/perfil";`]) {
    assert.deepEqual(analisar(c, fora, re).map((x) => x.tipo), ["fora"], c);
  }
  assert.equal(analisar(`isMobile\nhasTouch\n`, fora, re).length, 1);
});

test("spec dentro da regex, sem sinais ou só com sinal em comentário passa", () => {
  assert.deepEqual(analisar(`test("a", async ({ isMobile }) => {});`, dentro, re), []);
  assert.deepEqual(analisar(`test("a", async ({ page }) => {});`, fora, re), []);
  assert.deepEqual(analisar(`// isMobile só no comentário\nconst a = 1;`, fora, re), []);
});

test("amarrar ao nome de perfil de toque reprova até dentro da regex; desktop e outros usos passam", () => {
  const am = (c, p = dentro) => analisar(c, p, re).filter((x) => x.tipo === "amarra");
  assert.equal(am(`test.skip(info.project.name !== "celular", "x");`).length, 1);
  assert.equal(am(`if (info.project.name === 'tablet-1024') {}`).length, 1);
  assert.equal(am(`if (testInfo.project?.name === "celular-pequeno") {}`, fora).length, 1);
  assert.equal(am(`test.skip(info.project.name !== "desktop", "x");`).length, 0);
  assert.equal(am(`const e = \`a.\${info.project.name}@nitrous.test\`;`).length, 0);
});

test("`// toque:ok motivo` libera; sem motivo não", () => {
  assert.deepEqual(analisar(`// toque:ok escolhe a janela sozinho\ntest.use({ hasTouch: true });\ntest.skip(i.project.name !== "celular", "x");`, fora, re), []);
  assert.equal(analisar(`// toque:ok\ntest.use({ hasTouch: true });`, fora, re).length, 1);
});

// TEST-48: o nome do projeto comparado a "desktop" (o perfil de mouse não é o único computador: um de 2560 px ou um tablet com mouse quebraria o spec)
const desk = (c, p = dentro) => analisar(c, p, re).filter((x) => x.tipo === "desktop");

test("TEST-48: project.name e projeto.name comparados a desktop reprovam, com aspas duplas ou simples e nas duas ordens", () => {
  for (const c of [
    `const toque = info.project.name !== "desktop";`,
    `const larguras = info.project.name === "desktop" ? [1920, 1366] : [u.viewport!.width];`,
    `if (test.info().project.name !== "desktop") await verificaLayout(page);`,
    `...(projeto.name === "desktop" ? { viewport: { width: 1366, height: 768 } } : {})`,
    `test.skip(info.project.name === 'desktop', 'Folha de toque');`,
    `if (testInfo.project?.name == "desktop") {}`,
    `const toque = "desktop" !== info.project.name;`,
    `const ctx = await browser.newContext({ ...(nome === "desktop" ? { viewport: v } : {}) });`,
    "const t = name !== `desktop`;",
  ]) assert.equal(desk(c).length, 1, c);
  assert.equal(desk(`a(info.project.name !== "desktop");\nb(projeto.name === "desktop");`).length, 2);
});

test("TEST-48: o e-mail com o nome do projeto, hasTouch, o data-ui e o nome de outro perfil não são o achado", () => {
  for (const c of [
    "const e = `a.${info.project.name}@nitrous.test`;",
    `const toque = !!info.project.use.hasTouch;`,
    `const toque = perfil(info).toque;`,
    `const toque = (await page.locator("html").getAttribute("data-ui")) !== "desktop";`,
    `const toque = document.documentElement.dataset.ui !== "desktop";`,
    `await expect(page.locator("html")).toHaveAttribute("data-ui", "desktop");`,
    `await expect.poll(() => modoAtual(page)).toBe("desktop");`,
    `// info.project.name !== "desktop" só no comentário`,
  ]) assert.equal(desk(c).length, 0, c);
});

test("TEST-48: helpers/perfil.ts é o dono e fica de fora; `// toque:ok motivo` libera", () => {
  assert.equal(desk(`return info.project.name !== "desktop";`, "e2e/tests/helpers/perfil.ts").length, 0);
  assert.equal(desk(`return info.project.name !== "desktop";`, "e2e/tests/helpers/outro.ts").length, 1);
  assert.equal(desk(`// toque:ok escolhe a janela sozinho\nconst t = info.project.name !== "desktop";`).length, 0);
  assert.equal(desk(`// toque:ok\nconst t = info.project.name !== "desktop";`).length, 1);
});

// TEST-55: os pontos cegos da guarda (apelido, ["name"], switch, includes/startsWith/regex, comparação quebrada em linhas)
const ach = (c, p = dentro) => analisar(c, p, re).filter((x) => x.tipo !== "fora");

test("TEST-55: o apelido do projeto (um nível) entra na regra do nome", () => {
  for (const c of [
    `const p = info.project;\nif (p.name !== "desktop") {}`,
    `const proj = test.info().project;\nconst t = proj?.name === "desktop";`,
    `const projeto: TestProject = info.project;\nif (projeto.name === "celular") {}`,
    `const { project } = info;\nconst t = project.name !== "desktop";`,
    `const { project: p } = info;\nconst t = p.name !== "desktop";`,
    `const sufixo = info.project.name;\nif (sufixo === "celular") {}`,
    `const sufixo = info.project?.name;\nconst t = "desktop" !== sufixo;`,
    `const { name } = info.project;\nif (name === "desktop") {}`,
    `const { name: perfilNome, use } = info.project;\nif (perfilNome === "tablet-retrato") {}`,
    `const { project: { name: n } } = info;\nconst t = n !== "desktop";`,
  ]) assert.equal(ach(c).length, 1, c);
  assert.equal(ach(`const p = info.project;\nif (p.name === "celular") {}`)[0].tipo, "amarra");
  assert.equal(ach(`const p = info.project;\nif (p.name === "desktop") {}`)[0].tipo, "desktop");
});

test("TEST-55: project[\"name\"] (aspas duplas, simples e crase) reprova", () => {
  for (const c of [`if (info.project["name"] !== "desktop") {}`, `if (info.project['name'] === "celular") {}`, `if (projeto?.["name"] === "desktop") {}`, `const p = info.project;\nif (p["name"] !== "desktop") {}`])
    assert.equal(ach(c).length, 1, c);
});

test("TEST-55: switch sobre o nome do projeto com um perfil num case reprova", () => {
  assert.equal(ach(`switch (info.project.name) {\n  case "desktop":\n    return 1;\n}`)[0].tipo, "desktop");
  assert.equal(ach(`switch (info.project.name) {\n  case "celular":\n    return 1;\n}`)[0].tipo, "amarra");
  assert.equal(ach(`switch (info.project.name.toLowerCase()) { default: break; case 'tablet-1024': break; }`).length, 1);
  assert.equal(ach(`const p = info.project;\nswitch (p.name) {\n case "desktop": break;\n}`).length, 1);
  assert.equal(ach(`switch (info.project.name) {\n  case "outro": return 1;\n}`).length, 0, "sem nome de perfil no case não é o achado");
  assert.equal(ach(`switch (tipo) {\n  case "desktop": return 1;\n}`).length, 0, "switch de outra coisa passa");
});

test("TEST-55: includes, startsWith, endsWith, match, regex e Set com o nome do projeto e um nome de perfil reprovam", () => {
  for (const c of [
    `if (["celular", "tablet-retrato"].includes(info.project.name)) {}`,
    `if (['desktop'].includes(info.project.name)) {}`,
    `if (["celular",\n  "tablet-retrato"].includes(\n info.project.name)) {}`,
    `if (new Set(["celular", "tablet-1024"]).has(info.project.name)) {}`,
    `if (info.project.name.startsWith("tablet")) {}`,
    `if (info.project.name.endsWith("pequeno")) {}`,
    `if (info.project.name.includes("celular")) {}`,
    `if (info.project.name.match(/^tablet/)) {}`,
    `if (info.project.name.toLowerCase().includes("desktop")) {}`,
    `if (/celular/.test(info.project.name)) {}`,
    `if (/^(celular|tablet)/i.test(info.project.name)) {}`,
    `if (new RegExp("tablet").test(info.project.name)) {}`,
    `const p = info.project;\nif (p.name.startsWith("tablet")) {}`,
    `const n = info.project.name;\nif (n.includes("celular")) {}`,
  ]) assert.equal(ach(c).length, 1, c);
});

test("TEST-55: a comparação quebrada em linhas reprova, na linha onde começa", () => {
  for (const c of [`if (info.project.name\n  !== "desktop") {}`, `if (info.project.name ===\n  "desktop") {}`, `if ("desktop"\n  !==\n  info.project.name) {}`, `if (info.project\n  .name\n  === "celular") {}`])
    assert.equal(ach(c).length, 1, c);
  assert.equal(ach(`const a = 1;\nif (info.project.name\n  !== "desktop") {}`)[0].linha, 2);
});

test("TEST-55: o que só formata o nome (e-mail, sufixo, replace, hasTouch) e usos sem nome de perfil continuam passando", () => {
  for (const c of [
    "const e = `a.${info.project.name}@nitrous.test`;",
    "const sufixo = info.project.name;\nconst e = `a.${sufixo}@nitrous.test`;",
    `const s = info.project.name.replace(/[^a-z0-9]/g, "");`,
    `const toque = !!info.project.use.hasTouch;`,
    `const { use } = info.project;\nconst t = use.hasTouch;`,
    `const p = info.project;\nconst t = p.use.viewport!.width;`,
    `const { name } = info.project;\nconst arq = \`img-\${name}.png\`;`,
    `if (["a", "b"].includes(info.project.name)) {}`,
    `if (info.project.name.startsWith("loja")) {}`,
    `if (/loja/.test(info.project.name)) {}`,
    `const lista = ["celular"];\nif (lista.includes(produto.codigo)) {}`,
    `if (produto.name === "desktop gamer") {}`,
    `// switch (info.project.name) { case "desktop": }\n// ["celular"].includes(info.project.name)`,
  ]) assert.equal(ach(c).length, 0, c);
});

test("TEST-55: helpers/perfil.ts (dono) segue de fora só para desktop; `// toque:ok motivo` libera os usos novos", () => {
  assert.equal(ach(`switch (info.project.name) { case "desktop": break; }`, "e2e/tests/helpers/perfil.ts").length, 0);
  assert.equal(ach(`switch (info.project.name) { case "desktop": break; }`, "e2e/tests/helpers/outro.ts").length, 1);
  assert.equal(ach(`// toque:ok o teste escolhe o perfil\nconst p = info.project;\nif (p.name !== "desktop") {}`).length, 0);
  assert.equal(ach(`// toque:ok\nconst p = info.project;\nif (p.name !== "desktop") {}`).length, 1);
});

test("TEST-55: o achado do nome e o «fora» não se escondem um ao outro", () => {
  const r = analisar(`test.use({ hasTouch: true });\nconst p = info.project;\nif (p.name !== "desktop") {}`, fora, re);
  assert.deepEqual(r.map((x) => x.tipo).sort(), ["desktop", "fora"]);
});

test("TEST-49: o repositório passa sem exceção: não há teto, nenhum spec compara o nome do projeto a desktop", () => {
  assert.ok(!existsSync(new URL("./check-specs-toque.teto.json", import.meta.url)), "o teto do TEST-48 foi apagado: não volte com ele");
  const saida = execFileSync(process.execPath, [new URL("./check-specs-toque.mjs", import.meta.url).pathname], { encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] });
  assert.match(saida, /check-specs-toque: ok/);
  assert.doesNotMatch(saida, /aviso:/);
});
