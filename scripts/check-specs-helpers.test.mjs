// Testa o scripts/check-specs-helpers.mjs com código sintético bom e ruim. Rode: node --test scripts/check-specs-helpers.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { analisar, analisarToque, DONOS, funcaoDeApiLocal, SPEC_DE_TOQUE } from "./check-specs-helpers.mjs";
import { arquivosDe } from "./lib/varredor.mjs";

const nomes = (c) => analisar(c).map((a) => a.nome);

test("cópia de cadastrarEmpresa, apiLogada e entrar reprova, com ou sem async/export", () => {
  assert.deepEqual(nomes(`async function cadastrarEmpresa(page: Page, empresa: string, mail: string) {}`), ["cadastrarEmpresa"]);
  assert.deepEqual(nomes(`async function apiLogada(request: APIRequestContext) {}`), ["apiLogada"]);
  assert.deepEqual(nomes(`export async function entrar(page: Page, email: string) {}`), ["entrar"]);
  assert.deepEqual(nomes(`function entrar(p) {}`), ["entrar"]);
  assert.deepEqual(nomes(`  async function cadastrarEmpresa(p: Page) {}`), ["cadastrarEmpresa"]);
});

test("cópia das datas (hojeBR, somaDias) reprova em const, let e var", () => {
  assert.deepEqual(nomes(`const hojeBR = () => new Date().toLocaleDateString("sv-SE", { timeZone: "America/Sao_Paulo" });`), ["hojeBR"]);
  assert.deepEqual(nomes(`const somaDias = (iso: string, n: number) => {\n  return iso;\n};`), ["somaDias"]);
  assert.deepEqual(nomes(`export const somaDias = (iso, n) => iso;`), ["somaDias"]);
  assert.deepEqual(nomes(`let hojeBR = () => "";`), ["hojeBR"]);
});

test("cada cópia é um achado, com a linha certa", () => {
  const c = `import { x } from "y";\nasync function cadastrarEmpresa() {}\n\nconst hojeBR = () => "";\n`;
  assert.deepEqual(analisar(c).map((a) => [a.nome, a.linha]), [["cadastrarEmpresa", 2], ["hojeBR", 4]]);
});

test("importar o helper, importar com alias, chamar e comentar passam", () => {
  assert.deepEqual(analisar(`import { apiLogada, cadastrarEmpresa, entrar } from "./helpers/empresa";`), []);
  assert.deepEqual(analisar(`import { hoje as hojeBR, somarDias } from "./datas";`), []);
  assert.deepEqual(analisar(`await cadastrarEmpresa(page, "A", "a@nitrous.test");\nconst api = await apiLogada(request, EMAIL);\nawait entrar(page, email);`), []);
  assert.deepEqual(analisar(`// async function entrar(page) {} copiada\n/* const hojeBR = 1; */\nconst texto = "function apiLogada(";`), []);
  assert.deepEqual(analisar(`const hoje = hojeBR();\nconst d = somaDias(hoje, 1);`), []);
});

test("nomes parecidos passam (entrarNaTela, apiLogadaComo, hojeBRT)", () => {
  assert.deepEqual(analisar(`async function entrarNaTela(page) {}\nasync function apiLogadaComo(r) {}\nconst hojeBRT = 1;\nconst somaDiasUteis = 1;`), []);
});

const toques = (c) => analisarToque(c).map((a) => a.nome);

test("TEST-34: toque de dedo escrito à mão reprova (Input.dispatchTouchEvent e centro copiado)", () => {
  assert.deepEqual(toques(`await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [p] });`), ["Input.dispatchTouchEvent"]);
  assert.deepEqual(toques(`const envia = (t) => cdp.send('Input.dispatchTouchEvent', t);`), ["Input.dispatchTouchEvent"]);
  assert.deepEqual(toques(`async function centro(l: Locator) {}`), ["centro"]);
  assert.deepEqual(toques(`export function centro(l) {}`), ["centro"]);
  assert.deepEqual(toques(`const centro = async (l: Locator): Promise<Ponto> => {};`), ["centro"]);
  assert.deepEqual(toques(`const centro = (l: Locator) => 1;`), ["centro"]);
});

test("TEST-34: importar o toque, comentar e variável chamada centro passam", () => {
  assert.deepEqual(toques(`import { arrastar, centro, dedo } from "./helpers/toque";\nawait arrastar(page, await centro(campo), fim);`), []);
  assert.deepEqual(toques(`// Input.dispatchTouchEvent de verdade\n/* function centro(l) {} */`), []);
  assert.deepEqual(toques(`const centro = (await post("/centros-custo", { nome: "Loja" })).id as string;`), []);
  assert.deepEqual(toques(`async function centroDeCusto(page) {}`), []);
});

test("TEST-36: centro copiado sem tipo reprova só quando o corpo mexe em posição ou locator", () => {
  assert.deepEqual(toques(`const centro = async (l) => {`).length, 0); // corpo ainda não dá para ver: sem uso, passa
  assert.deepEqual(toques(`const centro = async (l) => {\n  const b = await l.boundingBox();\n};`), ["centro"]);
  assert.deepEqual(toques(`const centro = async (l) => (await l.boundingBox())!;`), ["centro"]);
  assert.deepEqual(toques(`let centro = async (campo: Locator) => {\n  await campo.scrollIntoView();\n};`), ["centro"]);
  assert.deepEqual(toques(`var centro = (el: any): Promise<Ponto> =>\n  el.locator("x").first().boundingBox();`), ["centro"]);
  assert.deepEqual(toques(`const centro = l => l.first().boundingBox();`), ["centro"]);
  assert.deepEqual(toques(`export const centro = async l =>\n  l.boundingBox();`), ["centro"]);
  assert.deepEqual(toques(`const centro = (l) => l.locator("i");`), ["centro"]);
  assert.deepEqual(toques(`function centro(l) {}`), ["centro"]);
});

test("TEST-36: dado chamado centro e seta sem corpo de toque passam", () => {
  assert.deepEqual(toques(`const centro = (await post("/centros-custo", { nome: "Loja" })).id as string;`), []);
  assert.deepEqual(toques(`const centro = await post("/centros-custo", { nome: "Loja" });`), []);
  assert.deepEqual(toques(`const centro = async () => (await post("/x", {})).id;`), []);
  assert.deepEqual(toques(`const centro = 3;`), []);
  assert.deepEqual(toques(`const centro = (x) => x.id; // boundingBox`), []);
});

test("TEST-37: e-mail @nitrous.test só com o relógio reprova, com ou sem toString(36), no meio do texto ou no fim", () => {
  const nome = "e-mail só com o relógio";
  assert.deepEqual(nomes("await p.getByLabel(\"E-mail\").fill(`cf09.${Date.now()}@nitrous.test`);"), [nome]);
  assert.deepEqual(nomes("const email = `${Date.now()}@nitrous.test`;"), [nome]);
  assert.deepEqual(nomes("const email = `roi.${Date.now().toString(36)}.${info.retry}@nitrous.test`;"), [nome]);
  assert.deepEqual(nomes("email: `cf05.${width}.${Date.now()}@nitrous.test`,"), [nome]);
  assert.deepEqual(analisar("\n\nconst e = `x.${Date.now()}@nitrous.test`;").map((a) => a.linha), [3]);
});

test("TEST-37: e-mail com perfil, com emailUnico, sem relógio ou comentado passa", () => {
  assert.deepEqual(nomes("const email = `col5.${info.project.name}.${Date.now()}@nitrous.test`;"), []);
  assert.deepEqual(nomes("const email = `m13.${perfil}.${Date.now()}@nitrous.test`;"), []);
  assert.deepEqual(nomes("const email = emailUnico(\"cf09\", info);"), []);
  assert.deepEqual(nomes("const email = `fiscal@nitrous.test`;"), []);
  assert.deepEqual(nomes("const nome = `Equipe ${Date.now()}`;"), []);
  assert.deepEqual(nomes("// `cf09.${Date.now()}@nitrous.test` é o jeito antigo\n/* `x.${Date.now()}@nitrous.test` */"), []);
});

test("TEST-38: constante de módulo do relógio num e-mail @nitrous.test reprova, com run, sufixo, EMAIL ou let", () => {
  const nome = "e-mail com o relógio de módulo";
  assert.deepEqual(nomes("const run = Date.now().toString(36);\ntest(\"a\", async () => {\n  const email = `agenda.${run}.${largura}@nitrous.test`;\n});"), [nome]);
  assert.deepEqual(nomes("const sufixo = Date.now().toString(36);\nconst admin = () => `x.${run2}.${sufixo}@nitrous.test`;"), [nome]);
  assert.deepEqual(nomes("let run = Date.now().toString(36) + Math.floor(Math.random() * 1000).toString(36);\nconst EMAIL = `carteira.${run}@nitrous.test`;"), [nome]);
  assert.deepEqual(nomes("export const run: string = `${Date.now()}`;\nawait p.getByLabel(\"E-mail\").fill(`a.${run}@nitrous.test`);"), [nome]);
  assert.deepEqual(analisar("const run = Date.now().toString(36);\n\nconst e = `a.${run}@nitrous.test`;").map((x) => x.linha), [3]);
});

test("TEST-38: com emailUnico, com perfil na linha, sem e-mail ou spec sem toque passa", () => {
  const topo = "const run = Date.now().toString(36);\n";
  assert.deepEqual(nomes(topo + "const email = emailUnico(\"agenda\", info);"), []);
  assert.deepEqual(nomes(topo + "const emails = emailsUnicos(\"campo\", testInfo);"), []);
  assert.deepEqual(nomes(topo + "const email = `fiscal.${projeto.name}.${run}@nitrous.test`;"), []);
  assert.deepEqual(nomes(topo + "await p.getByLabel(\"Nome da empresa\").fill(`Agenda ${run}`);"), []);
  assert.deepEqual(nomes(topo + "const nome = `Cliente ${run}`;\nconst e = \"fiscal@nitrous.test\";"), []);
  assert.deepEqual(nomes(topo + "const e = `a.${corrida}@nitrous.test`;\nconst f = `b.${obj.run}@nitrous.test`;"), []);
  assert.deepEqual(nomes("test(\"x\", async () => {\n  const run = Date.now().toString(36);\n  const e = emailUnico(\"a\", info);\n});"), []);
  assert.deepEqual(nomes(topo + "// const e = `a.${run}@nitrous.test`;"), []);
  assert.deepEqual(analisar(topo + "const e = `a.${run}@nitrous.test`;", { toque: false }), []);
});

test("TEST-38: SPEC_DE_TOQUE segue o filtro de toque do playwright.config.ts", () => {
  for (const ok of ["e2e/tests/mobile-agenda.spec.ts", "e2e/tests/painel.spec.ts", "e2e/tests/fiscal-homologacao.spec.ts", "mobile-x.spec.ts"]) assert.ok(SPEC_DE_TOQUE.test(ok), ok);
  for (const no of ["e2e/tests/vendas.spec.ts", "/home/rfl/trem-mobile-final/e2e/tests/vendas.spec.ts", "e2e/tests/mobile/vendas.spec.ts"]) assert.ok(!SPEC_DE_TOQUE.test(no), no);
});

test("TEST-38: constante só do relógio declarada dentro do describe ou do teste também reprova", () => {
  const nome = "e-mail com o relógio de módulo";
  assert.deepEqual(nomes("test(\"a\", async ({ page }) => {\n  const run = `${Date.now().toString(36)}`;\n  const email = `x.${run}@nitrous.test`;\n});"), [nome]);
  assert.deepEqual(nomes("test.describe.serial(\"a\", () => {\n  const sufixo = `${page.viewportSize()?.width ?? 0}.${Date.now().toString(36)}`;\n  const e = `x.${sufixo}@nitrous.test`;\n});"), [nome]);
  assert.deepEqual(nomes("test(\"a\", async () => {\n  const run = `${Date.now().toString(36)}${Math.floor(Math.random() * 1000)}`;\n  await p.fill(`x.${run}@nitrous.test`);\n});"), [nome]);
});

test("TEST-38: constante com perfil, randomUUID ou Math.random().toString(36) na declaração passa", () => {
  assert.deepEqual(nomes("test(\"a\", async (_, info) => {\n  const run = `${Date.now().toString(36)}${info.project.name}`;\n  const e = `x.${run}@nitrous.test`;\n});"), []);
  assert.deepEqual(nomes("test(\"a\", async () => {\n  const run = `${Date.now()}-${Math.random().toString(36).slice(2)}`;\n  const e = `x.${run}@nitrous.test`;\n});"), []);
  assert.deepEqual(nomes("test(\"a\", async () => {\n  const run = randomUUID().slice(0, 8);\n  const e = `x.${run}@nitrous.test`;\n});"), []);
});

test("TEST-38: o filtro de toque do guarda é o mesmo literal do playwright.config.ts", () => {
  const config = readFileSync(new URL("../e2e/playwright.config.ts", import.meta.url), "utf8");
  const m = config.match(/^const toque = \/(.+)\/;/m);
  assert.ok(m, "const toque = /…/ não encontrado em e2e/playwright.config.ts");
  assert.equal(SPEC_DE_TOQUE.source, new RegExp(m[1]).source);
});

test("TEST-43: a busca em folha do toque escrita à mão reprova, com qualquer nome de variável; escolherOpcaoToque e comentário passam (o ternário de dois getByRole é do TEST-46)", () => {
  const nome = "busca em folha do toque escrita à mão";
  assert.deepEqual(nomes(`const item = page.getByRole(toque ? "button" : "textbox", { name: nomeBusca, exact: true });`), [nome]);
  assert.deepEqual(nomes(`  const busca2 = page.getByRole(touch ? "button" : "textbox", { name: nomeBusca, exact: true });`), [nome]);
  assert.deepEqual(nomes(`const campo = page.getByRole(hasTouch ? "button" : "textbox", { name: rotulo, exact: true });`), [nome]);
  assert.deepEqual(nomes(`const e = page.getByRole(info.project.use.isMobile ? 'button' : 'textbox', { name: campo });`), [nome]);
  assert.deepEqual(analisar(`await a();\nconst entrada = page.getByRole(isMobile\n? "button" : "textbox", { name: x });\nconst y = page.getByRole(toque ? "button" : "textbox", { name: x });`).map((a) => a.linha), [4]);
  assert.deepEqual(analisar(`import { escolherOpcaoToque } from "./helpers/campos";\nawait escolherOpcaoToque(page, toque, "Cliente", "Ana", /Ana/);`), []);
  assert.deepEqual(analisar(`// page.getByRole(toque ? "button" : "textbox", { name })\n/* page.getByRole(touch ? "button" : "textbox") */`), []);
  assert.deepEqual(analisar(`await page.getByRole("dialog", { name: "Cliente" }).getByRole("textbox").fill("x");`), []);
});

test("TEST-43: helpers/campos.ts é dono (o guarda não varre) e o teto não guarda mais os dois specs do TEST-40", () => {
  const guarda = readFileSync(new URL("./check-specs-helpers.mjs", import.meta.url), "utf8");
  assert.match(guarda, /const DONOS = \[[^\]]*"e2e\/tests\/helpers\/campos\.ts"/);
  // o mobile-roi entrou no teto só pelo cadastro à mão (TEST-52) e saiu no TEST-54: o spec não tem mais achado nenhum
  const roi = readFileSync(new URL("../e2e/tests/mobile-roi.spec.ts", import.meta.url), "utf8");
  assert.deepEqual(analisar(roi), []);
  // e o mobile-adiantamento-fornecedor (TEST-40) também não tem: sem teto, o guarda reprovaria qualquer achado
  const adiantamento = readFileSync(new URL("../e2e/tests/mobile-adiantamento-fornecedor.spec.ts", import.meta.url), "utf8");
  assert.deepEqual(analisar(adiantamento, { toque: true, arquivo: "e2e/tests/mobile-adiantamento-fornecedor.spec.ts" }), []);
  const helper = readFileSync(new URL("../e2e/tests/helpers/campos.ts", import.meta.url), "utf8");
  assert.match(helper, /export async function escolherOpcaoToque\(page: Page, toque: boolean, campo: string, busca: string, nome: string \| RegExp = busca\)/);
});

test("TEST-46: o ternário de dois getByRole (button e textbox) reprova, na mesma linha, com o ramo : na seguinte e nas duas ordens", () => {
  const nome = "busca em folha do toque escrita à mão (ternário de dois getByRole)";
  assert.deepEqual(nomes(`const campoCliente = toque ? page.getByRole("button", { name: "Cliente", exact: true }) : page.getByRole("textbox", { name: "Cliente", exact: true });`), [nome]);
  assert.deepEqual(nomes(`  const busca = touch ? page.getByRole("button", { name: "Cliente", exact: true }) : page.getByRole("textbox", { name: "Cliente", exact: true });`), [nome]);
  assert.deepEqual(nomes(`const campo = hasTouch ? page.getByRole('button', { name: campoNome }) : page.getByRole('textbox', { name: campoNome });`), [nome]);
  assert.deepEqual(nomes(`const campo = isMobile ? page.getByRole("textbox", { name: "Cliente" }) : page.getByRole("button", { name: "Cliente" });`), [nome]);
  assert.deepEqual(nomes(`const campo = info.project.use.hasTouch ? dialogo.getByRole("button", { name: "Cliente" }) : dialogo.getByRole("textbox", { name: "Cliente" });`), [nome]);
  // o ramo : na linha seguinte (e o ? na seguinte): a linha do ? é a do achado, uma vez só
  assert.deepEqual(analisar(`await a();\nconst campo = toque\n  ? page.getByRole("button", { name: "Cliente", exact: true })\n  : page.getByRole("textbox", { name: "Cliente", exact: true });`).map((a) => a.linha), [3]);
  assert.deepEqual(analisar(`const campo = toque ? page.getByRole("button", { name: "Cliente", exact: true })\n  : page.getByRole("textbox", { name: "Cliente", exact: true });`).map((a) => a.linha), [1]);
  assert.deepEqual(analisar(`const buscaForm = await getCampo();\nconst campo = touch ? page.getByRole("button", { name: "Cliente" }) : page.getByRole("textbox", { name: "Cliente" });\nawait campo.click();`).map((a) => a.linha), [2]);
});

test("TEST-46: escolherOpcaoToque, campoBusca/caixaBusca, a variável busca com um getByRole(button) só e os outros ternários passam", () => {
  assert.deepEqual(analisar(`import { campoBusca, caixaBusca, escolherOpcaoToque } from "./helpers/campos";\nawait escolherOpcaoToque(page, toque, "Cliente", "Ana", /Ana/);\nconst c = campoBusca(page, toque, "Cliente");\nconst b = caixaBusca(page, toque, "Cliente");`), []);
  assert.deepEqual(analisar(`const busca = page.getByRole("button", { name: "Cliente", exact: true });\nawait busca.click();`), []);
  assert.deepEqual(analisar(`const busca = page.getByRole("textbox", { name: "Cliente", exact: true });\nawait busca.fill("x");`), []);
  assert.deepEqual(analisar(`const dois = page.getByRole("button", { name: "Salvar" });\nconst caixa = page.getByRole("textbox", { name: "Nome" });`), []);
  // o mesmo papel nos dois ramos não é a busca em folha
  assert.deepEqual(analisar(`const b = ok ? page.getByRole("button", { name: "Salvar" }) : page.getByRole("button", { name: "Gravar" });`), []);
  // um ternário comum antes de um getByRole não conta
  assert.deepEqual(analisar(`const t = ok ? "a" : "b";\nconst c = page.getByRole("button", { name: t });\nconst d = page.getByRole("textbox", { name: t });`), []);
  assert.deepEqual(analisar(`// const campo = toque ? page.getByRole("button", { name: "Cliente" }) : page.getByRole("textbox", { name: "Cliente" });\n/* toque ? page.getByRole("button", { name: x }) : page.getByRole("textbox", { name: x }) */`), []);
});

test("TEST-46: campos.ts tem campoBusca e caixaBusca, escolherOpcaoToque chama as duas e o teto não guarda mais o mobile-formularios", () => {
  const helper = readFileSync(new URL("../e2e/tests/helpers/campos.ts", import.meta.url), "utf8");
  assert.match(helper, /export function campoBusca\(page: Page, toque: boolean, campo: string, dentro: Page \| Locator = page\): Locator/);
  assert.match(helper, /export function caixaBusca\(page: Page, toque: boolean, campo: string, dentro: Page \| Locator = page\): Locator/);
  assert.match(helper, /await campoBusca\(page, toque, campo\)\.click\(\);\s*await caixaBusca\(page, toque, campo\)\.fill\(busca\);/);
  const formularios = readFileSync(new URL("../e2e/tests/mobile-formularios.spec.ts", import.meta.url), "utf8");
  assert.deepEqual(analisar(formularios, { toque: true, arquivo: "e2e/tests/mobile-formularios.spec.ts" }), []);
});

test("TEST-40: cópia de escolher reprova, com ou sem async/export; escolherOpcao importado e nomes parecidos passam", () => {
  assert.deepEqual(nomes("async function escolher(page: Page, label: string, termo: string, opcao: string | RegExp) {\n}"), ["escolher"]);
  assert.deepEqual(nomes("export function escolher(page, toque, campo, busca, nome) {}"), ["escolher"]);
  assert.deepEqual(analisar("\n  async function escolher(page: Page) {}").map((a) => [a.nome, a.linha]), [["escolher", 2]]);
  assert.deepEqual(analisar(`import { escolherOpcao } from "./helpers/campos";\nawait escolherOpcao(page, "Cliente", "Ana", "Ana");\nawait escolher(page, "Cliente", "Ana", "Ana");`), []);
  assert.deepEqual(analisar(`async function escolherCliente(page) {}\nasync function escolherOpcao(page) {}\n// async function escolher(page) {}`), []);
});

test("TEST-41: cópia de folhaCliente, folhaPag, linhaCat e cartaoRascunho reprova, com const, export ou function", () => {
  assert.deepEqual(nomes(`const folhaCliente = (p: Page) => p.getByRole("dialog", { name: "Para quem é o pedido?" });`), ["folhaCliente"]);
  assert.deepEqual(nomes(`const folhaPag = (p: Page) => p.getByRole("dialog", { name: "Como e quando vai pagar?" });`), ["folhaPag"]);
  assert.deepEqual(nomes(`const linhaCat = (p: Page, nome: string) => p.getByTestId("campo-produto").filter({ hasText: nome });`), ["linhaCat"]);
  assert.deepEqual(nomes(`const cartaoRascunho = (p: Page, cliente: string) => p.getByTestId("campo-rascunho").filter({ hasText: cliente });`), ["cartaoRascunho"]);
  assert.deepEqual(nomes(`export const linhaCat = async (p: Page, nome: string) => p.getByTestId("outro");`), ["linhaCat"]);
  assert.deepEqual(nomes(`function folhaPag(p: Page) {\n  return p.getByRole("dialog");\n}`), ["folhaPag"]);
  assert.deepEqual(analisar(`\nconst x = 1;\n  const folhaCliente: Fn = (p) => p.getByRole("dialog");`).map((a) => [a.nome, a.linha]), [["folhaCliente", 3]]);
});

test("TEST-41: o mesmo localizador com outro nome (a cópia disfarçada) reprova pelo corpo", () => {
  const achado = (c) => analisar(c).map((a) => a.nome.replace(/^\S+ /, ""));
  assert.deepEqual(achado(`const folha = (p: Page) => p.getByRole("dialog", { name: "Para quem é o pedido?" });`), ["(localizador do Modo vendedor copiado)"]);
  assert.deepEqual(achado(`const pag = (p: Page) => p.getByRole("dialog", { name: "Como e quando vai pagar?" });`), ["(localizador do Modo vendedor copiado)"]);
  assert.deepEqual(achado(`const linha = (page: Page, nome: string) => page.getByTestId("campo-produto").filter({ hasText: nome });`), ["(localizador do Modo vendedor copiado)"]);
  assert.deepEqual(achado(`const cartao = (p: Page, cliente: string) => p.getByTestId("campo-rascunho").filter({ hasText: cliente });`), ["(localizador do Modo vendedor copiado)"]);
  assert.deepEqual(analisar(`const folha = async (p) => p.getByRole("dialog", { name: "Para quem é o pedido?" });`).map((a) => a.nome), ["folha (localizador do Modo vendedor copiado)"]);
});

test("TEST-41: importar (com ou sem alias), chamar, variável solta, comentário e outros localizadores passam", () => {
  assert.deepEqual(analisar(`import { folhaCliente, folhaPag, linhaCat, cartaoRascunho } from "./helpers/pedido-passos";`), []);
  assert.deepEqual(analisar(`import { linhaCat as linha, folhaCliente as folha } from "./helpers/pedido-passos";`), []);
  assert.deepEqual(analisar(`await expect(folhaCliente(page)).toBeVisible();\nawait linhaCat(page, "Arroz").getByTestId("campo-mais").click();`), []);
  assert.deepEqual(analisar(`    const folhaCliente = page.getByRole("dialog", { name: "Para quem é o pedido?" });\n    const linha = page.getByTestId("campo-produto").filter({ hasText: nome });`), []);
  assert.deepEqual(analisar(`await page.getByTestId("campo-produto").filter({ hasText: nome }).click();\nawait expect(page.getByRole("dialog", { name: "Como e quando vai pagar?" })).toBeVisible();`), []);
  assert.deepEqual(analisar(`// const folhaCliente = (p: Page) => p.getByRole("dialog", { name: "Para quem é o pedido?" });`), []);
  assert.deepEqual(analisar(`const cartao = (page: Page, nome: string) => page.getByTestId("cliente-produto").filter({ hasText: nome });\nconst folhaAssin = (p: Page) => p.getByRole("dialog", { name: "Assinatura do cliente" });`), []);
  assert.deepEqual(nomes(`const folhaClienteAberta = (p: Page) => p.getByRole("dialog");\nconst linhaCatalogo = (p: Page) => p.getByTestId("outro");`), []);
});

test("TEST-41: o bloco de 4 localizadores como estava nos specs (cartao com outro nome) dá 4 achados", () => {
  const corpo = `const folhaCliente = (p: Page) => p.getByRole("dialog", { name: "Para quem é o pedido?" });
const folhaPag = (p: Page) => p.getByRole("dialog", { name: "Como e quando vai pagar?" });
const linhaCat = (p: Page, nome: string) => p.getByTestId("campo-produto").filter({ hasText: nome });
const cartao = (p: Page, cliente: string) => p.getByTestId("campo-rascunho").filter({ hasText: cliente });`;
  assert.equal(analisar(corpo).length, 4);
});

test("TEST-42: o dia de hoje em UTC reprova, com new Date(), com o -3h à mão, com substring ou split", () => {
  const nome = "dia de hoje em UTC";
  assert.deepEqual(nomes("const hoje = new Date().toISOString().slice(0, 10);"), [nome]);
  assert.deepEqual(nomes("const hoje = new Date(Date.now() - 3 * 3600_000).toISOString().slice(0, 10);"), [nome]);
  assert.deepEqual(nomes("data: new Date().toISOString().slice(0,10),"), [nome]);
  assert.deepEqual(nomes("const validade = new Date(Date.now() + 12 * 86_400_000).toISOString().slice(0, 10);"), [nome]);
  assert.deepEqual(nomes("const hoje = new Date().toISOString().substring(0, 10);"), [nome]);
  assert.deepEqual(nomes("const hoje = new Date().toISOString().split(\"T\")[0];"), [nome]);
  assert.deepEqual(analisar("\n\n    return d.toISOString().slice(0, 10);").map((a) => [a.nome, a.linha]), [[nome, 3]]);
});

test("TEST-42: a data pelo fuso do computador (getFullYear) reprova", () => {
  const nome = "data pelo fuso do computador";
  assert.deepEqual(nomes("const ano = new Date().getFullYear();"), [nome]);
  assert.deepEqual(nomes("return { ym: `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, \"0\")}`, d };"), [nome]);
});

test("TEST-42: a cópia de dia(n) reprova, em const, let, function, com tipo, async ou recuada", () => {
  const nome = "dia(n) copiado";
  assert.deepEqual(nomes("const dia = (n: number) => {\n  return somarDias(hoje(), n);\n};"), [nome]);
  assert.deepEqual(nomes("const dia = (atras: number) => somarDias(hoje(), -atras);"), [nome]);
  assert.deepEqual(nomes("    const dia = (atras: number) => new Date(hoje.getTime() - atras * 86_400_000).toLocaleDateString(\"sv-SE\", { timeZone: \"America/Sao_Paulo\" });"), [nome]);
  assert.deepEqual(nomes("let dia = (n) => n;"), [nome]);
  assert.deepEqual(nomes("const dia = n => n;"), [nome]);
  assert.deepEqual(nomes("const dia: (n: number) => string = (n) => hoje();"), [nome]);
  assert.deepEqual(nomes("export const dia = async (n: number) => hoje();"), [nome]);
  assert.deepEqual(nomes("function dia(n: number) {\n  return hoje();\n}"), [nome]);
});

test("TEST-42: hoje(), somarDias, importar com alias, o dia de Brasília por locale e nomes parecidos passam", () => {
  assert.deepEqual(analisar(`import { hoje as hojeBR, somarDias, somarMeses } from "./datas";\nconst h = hojeBR();\nconst d = somarDias(hoje(), -5);\nconst ano = Number(competenciaAtual().slice(0, 4));`), []);
  assert.deepEqual(analisar(`const diaBR = (n: number) => somarDias(hoje(), n);\nconst diasAtras = (n: number) => n;\nconst diaDoMes = 3;\nconst dia = 86_400_000;`), []);
  assert.deepEqual(analisar(`await s.meDoAparelho(Date.now() + 13 * dia);\nconst x = dia(3);\nconst y = obj.dia(2);`), []);
  assert.deepEqual(analisar(`const em = new Date().toISOString();\nconst hora = new Date().toISOString().slice(11, 16);\nconst agora = hojeISO.slice(0, 10);`), []);
  assert.deepEqual(analisar(`// const hoje = new Date().toISOString().slice(0, 10);\n/* const dia = (n) => n; */`), []);
});

test("TEST-44: o dia de hoje por toLocaleDateString(sv-SE) reprova, com aspas simples, duplas ou crase, com ou sem espaço, no hoje e no deslocado", () => {
  const nome = "dia de hoje por toLocaleDateString(sv-SE)";
  assert.deepEqual(nomes(`const hoje = new Date().toLocaleDateString("sv-SE", { timeZone: "America/Sao_Paulo" });`), [nome]);
  assert.deepEqual(nomes(`  const venc = new Date(Date.now() + 20 * 864e5).toLocaleDateString("sv-SE", { timeZone: "America/Sao_Paulo" });`), [nome]);
  assert.deepEqual(nomes(`const data = new Date(Date.now() - dias * 86_400_000).toLocaleDateString("sv-SE", { timeZone: "America/Sao_Paulo" });`), [nome]);
  assert.deepEqual(nomes(`const iso = (d: Date) => d.toLocaleDateString("sv-SE", { timeZone: "America/Sao_Paulo" });`), [nome]);
  assert.deepEqual(nomes(`const hoje=new Date().toLocaleDateString('sv-SE',{timeZone:'America/Sao_Paulo'});`), [nome]);
  assert.deepEqual(nomes("const d = x.toLocaleDateString(`sv-SE`);"), [nome]);
  assert.deepEqual(nomes(`const d = x.toLocaleDateString( "sv-SE" );`), [nome]);
  assert.deepEqual(nomes(`const t = "new Date().toLocaleDateString('sv-SE')";`), [nome]);
  // uma linha com a cópia e a data em UTC: um achado só (o primeiro padrão que bate)
  assert.equal(analisar(`const a = new Date().toLocaleDateString("sv-SE"); const b = new Date().toISOString().slice(0, 10);`).length, 1);
});

test("TEST-44: hoje(), somarDias(hoje(), n), diaDe(d), outros locales e outros formatos passam", () => {
  assert.deepEqual(analisar(`import { hoje, somarDias, diaDe } from "./datas";\nconst h = hoje();\nconst v = somarDias(hoje(), 20);\nconst d = diaDe(new Date(x));`), []);
  assert.deepEqual(analisar(`const br = new Date().toLocaleDateString("pt-BR", { timeZone: "America/Sao_Paulo" });`), []);
  assert.deepEqual(analisar(`const hora = new Date().toLocaleTimeString("sv-SE");\nconst f = new Intl.DateTimeFormat("sv-SE", { timeZone: "America/Sao_Paulo" });`), []);
  assert.deepEqual(analisar(`// const hoje = new Date().toLocaleDateString("sv-SE", { timeZone: "America/Sao_Paulo" });\n/* x.toLocaleDateString('sv-SE') */`), []);
  assert.deepEqual(analisar(`await page.getByText("sv-SE").click();\nconst s = "sv-SE";`), []);
});

test("TEST-44: nenhum spec do repositório escreve o dia por toLocaleDateString(sv-SE) fora do datas.ts", () => {
  let saida = "";
  try {
    saida = execFileSync("git", ["grep", "-n", "toLocaleDateString(.sv-SE", "--", "e2e/tests"], { encoding: "utf8", cwd: new URL("..", import.meta.url).pathname, stdio: ["ignore", "pipe", "ignore"] });
  } catch {
    // git grep sai com 1 quando não acha nada: é o esperado
  }
  assert.deepEqual(saida.split("\n").filter((l) => l && !l.startsWith("e2e/tests/datas.ts:")), []);
});

test("TEST-42: limites documentados passam (a variável cortada em outra linha, getUTC*, toJSON)", () => {
  assert.deepEqual(analisar(`const agora = new Date().toISOString();\nconst hoje = agora.slice(0, 10);`), []);
  assert.deepEqual(analisar(`const hoje = new Date().toJSON().slice(0, 10);`), []);
  assert.deepEqual(analisar(`const d = new Date(); const ano = d.getUTCFullYear();`), []);
  // o guarda lê o código, não entende texto: a conta entre aspas também conta (só comentário é tirado)
  assert.deepEqual(nomes(`const t = "new Date().toISOString().slice(0, 10)";`), ["dia de hoje em UTC"]);
});

test("TEST-42: nos donos (datas.ts) o cálculo é permitido: o guarda nem varre o dono", () => {
  const guarda = readFileSync(new URL("./check-specs-helpers.mjs", import.meta.url), "utf8");
  assert.match(guarda, /const DONOS = \[[^\]]*"e2e\/tests\/datas\.ts"/);
});

test("TEST-51: o enviar(metodo…) escrito no spec reprova, com const, let, export, function, tipo no retorno e recuado", () => {
  const nome = ["enviar(metodo…) copiado"];
  assert.deepEqual(nomes(`const enviar = async (metodo: "post" | "put", p: string, data: unknown) => {\n  return 1;\n};`), nome);
  assert.deepEqual(nomes(`    const enviar = async (metodo: "get" | "post" | "put", rota: string, data?: unknown) => {`), nome);
  assert.deepEqual(nomes(`  let enviar = async (metodo: string) => 1;`), nome);
  assert.deepEqual(nomes(`export const enviar = async (metodo: "post", p: string) => 1;`), nome);
  assert.deepEqual(nomes(`const enviar: Enviar = async (metodo, p) => 1;`), nome);
  assert.deepEqual(nomes(`async function enviar(metodo: "post" | "put", p: string) {}`), nome);
  assert.deepEqual(nomes(`function enviar(metodo, p) {}`), nome);
  assert.deepEqual(nomes(`const enviar = async ( metodo: "post", p: string) => 1;`), nome);
});

test("TEST-51: empresaPorApi/apiLogada, outro enviar (a migração, o do cartão) e comentário passam; dentro de helpers/ também", () => {
  assert.deepEqual(nomes(`const api = await empresaPorApi(request, { prefixo: "x", empresa: "X", nome: "Y" }, info);\nawait api.post("/a", {});`), []);
  assert.deepEqual(nomes(`async function enviar(page: Page, tipo: string, nome: string, buffer: Buffer) {}`), []);
  assert.deepEqual(nomes(`await page.getByTestId("cartoes-enviar").click();\nconst enviar = async (nome: string, arquivo: string) => {};`), []);
  assert.deepEqual(nomes(`// const enviar = async (metodo: "post", p: string) => 1;\n/* function enviar(metodo) {} */`), []);
  assert.deepEqual(analisar(`const enviar = async (metodo: "post" | "put", p: string, data: unknown) => 1;`, { emHelpers: true }), []);
});

test("TEST-59: a função de API com o método como parâmetro reprova com qualquer nome e em cada uma das 5 formas", () => {
  const achou = (c) => funcaoDeApiLocal(c).map((a) => a.nome);
  // (E) seta de uma linha sem async, fetch solto
  assert.deepEqual(achou(`const j = (m: string, p: string, data?: unknown) => page.request.fetch("/v1" + p, { method: m, headers: h, data });`), ["j(m…) copiado"]);
  // (D) api|call|chamar com o método em maiúsculas
  assert.deepEqual(achou(`const api = async (metodo: "GET" | "POST", p: string, data?: unknown) => {\n  const r = await page.request.fetch("/v1" + p, { method: metodo, headers, data });\n  return r.json();\n};`), ["api(metodo…) copiado"]);
  assert.deepEqual(achou(`function chamar(method, path, data) {\n  return page.request.fetch(\`/v1\${path}\`, { method, headers, data });\n}`), ["chamar(method…) copiado"]);
  assert.deepEqual(achou(`    const call = async (method: string, path: string, data?: unknown) => {\n      const r = await page.request.fetch(\`/v1\${path}\`, { method, headers, data });`), ["call(method…) copiado"]);
  // a declaração com os parâmetros em 4 linhas
  assert.deepEqual(achou(`const chamar = async (\n  metodo: "GET" | "POST",\n  p: string,\n  data?: unknown,\n) => {\n  const r = await request.fetch("/v1" + p, { method: metodo, headers, data });\n};`), ["chamar(metodo…) copiado"]);
  // (A) send com request[m]
  assert.deepEqual(achou(`const send = async (m: "put" | "post", u: string, data: unknown) => {\n  const x = await request[m](base + "/v1" + u, { headers: h, data });\n};`), ["send(m…) copiado"]);
  // (C) api[metodo](url, …): o primeiro parâmetro é a URL, o método vem depois
  assert.deepEqual(achou(`const post = async (url: string, data: unknown, metodo: "post" | "put" = "post") => {\n  const r = await api[metodo](url, { headers: H, data });\n  return r.json();\n};`), ["post(…[método]…) copiado"]);
  assert.deepEqual(achou(`const api = async (metodo: "post" | "put" | "get", path: string, data?: unknown) => {\n  const r = await page.request[metodo](\`/v1\${path}\`, { headers, data });\n};`), ["api(metodo…) copiado"]);
  // o /v1 depois de `}` ou de `+` (a base já traz o /v1 ou vem de ${base}), e o nome clássico sem /v1 (fetch(base + p))
  assert.deepEqual(achou("const enviar2 = async (m: \"post\" | \"put\", p: string, data: unknown) => {\n  const x = await request[m](`${base}/v1${p}`, { headers, data });\n};"), ["enviar2(m…) copiado"]);
  assert.deepEqual(achou("const outra = async (metodo: string, p: string) => request.fetch(`${base}/v1${p}`, { method: metodo });"), ["outra(metodo…) copiado"]);
  assert.deepEqual(achou(`const api = async (method: string, p: string) => request.fetch(base + p, { method });`), ["api(method…) copiado"]);
  assert.deepEqual(achou(`const outra = async (method: string, p: string) => request.fetch(base + p, { method });`), []);
  // o analisar também a acha, com a linha da declaração
  assert.deepEqual(analisar(`import { x } from "y";\n\nconst j = (m: string, p: string) => request.fetch("/v1" + p, { method: m });\n`).map((a) => [a.nome, a.linha]), [["j(m…) copiado", 3]]);
});

test("TEST-59: chamar o helper, enviar(nome, arquivo), chamar(token), const get, comentário, texto entre aspas e marcador sem motivo", () => {
  const achou = (c) => funcaoDeApiLocal(c).map((a) => a.nome);
  assert.deepEqual(achou(`const r = await api.chamar("GET", "/x");\nawait api.chamar("POST", "/y", { a: 1 }, { status: 409 });`), []);
  assert.deepEqual(achou(`async function enviar(nome: string, arquivo: string) {\n  await request.post("/v1/arquivos", { multipart: { nome, arquivo } });\n}`), []);
  assert.deepEqual(achou(`const chamar = (token: string) => {\n  const h = { Authorization: token };\n  return { get: (p: string) => request.get("/v1" + p, { headers: h }) };\n};`), []);
  assert.deepEqual(achou(`const get = async (p: string) => (await request.get("/v1" + p, { headers })).json();`), []);
  // o primeiro parâmetro tem de ser só o método: `(m: number)` e `(method === "GET") ? …` não são
  assert.deepEqual(achou(`const dobra = (m: number) => request.fetch("/v1/x/" + m);`), []);
  assert.deepEqual(achou(`const alvo = (method === "GET") ? await request.fetch("/v1/a") : await request.fetch("/v1/b");`), []);
  assert.deepEqual(achou(`const q = (m: string, p: string) => request.fetch("/v1" + p, { method: m });`), ["q(m…) copiado"]);
  assert.deepEqual(achou(`const q = (m?: string) => request.fetch("/v1/z", { method: m });`), ["q(m…) copiado"]);
  // m numérico que não fala com a API, mesmo com um /v1 depois do corpo
  assert.deepEqual(achou(`const aoNorte = (m: number) => ({ latitude: BASE.lat + m / 111200 });\n\ntest("x", async () => {\n  await request.get("/v1/lojas");\n});`), []);
  assert.deepEqual(achou(`// const api = async (metodo: string, p: string) => request.fetch("/v1" + p, { method: metodo });\n/* const j = (m, p) => request.fetch("/v1" + p, { method: m }); */`), []);
  assert.deepEqual(achou(`const dica = "const api = async (metodo, p) => request.fetch('/v1' + p, { method: metodo })";`), []);
  // o marcador sem motivo não vale; com motivo vale (na linha ou na de cima)
  const decl = `const api = async (metodo: string, p: string) => request.fetch("/v1" + p, { method: metodo });`;
  assert.deepEqual(achou(`${decl} // api:ok`), ["api(metodo…) copiado"]);
  assert.deepEqual(achou(`// api:ok\n${decl}`), ["api(metodo…) copiado"]);
  assert.deepEqual(achou(`${decl} // api:ok devolve a resposta crua e o spec lê o status`), []);
  assert.deepEqual(achou(`// api:ok devolve a resposta crua\n${decl}`), []);
  // dentro de helpers/ o dono declara (clienteApi)
  assert.deepEqual(analisar(decl, { emHelpers: true }), []);
});

test("TEST-59: a janela do marcador continua a antiga: a linha da declaração ou a de cima, não a primeira linha do arquivo nem 3 linhas acima", () => {
  const achou = (c) => funcaoDeApiLocal(c).map((a) => a.nome);
  const decl = `const api = async (metodo: string, p: string) => request.fetch("/v1" + p, { method: metodo });`;
  const motivo = "// api:ok devolve a resposta crua";
  assert.deepEqual(achou(`${motivo}\n${decl}`), []);
  assert.deepEqual(achou(`${decl} ${motivo}`), []);
  assert.deepEqual(achou(`${motivo}\n\n${decl}`), ["api(metodo…) copiado"]);
  assert.deepEqual(achou(`${motivo}\nimport { x } from "y";\n\n\n${decl}`), ["api(metodo…) copiado"]);
  assert.deepEqual(achou(`import { x } from "y";\n${motivo}\n\n\n${decl}`), ["api(metodo…) copiado"]);
  // o método fixo (TEST-56) tem a janela maior
  const fixo = `const get = async (p: string) => (await request.get("/v1" + p, { headers })).json();`;
  assert.deepEqual(funcaoDeApiLocal(`${motivo}\n\n\n${fixo}`, { metodoFixo: true }), []);
  assert.deepEqual(funcaoDeApiLocal(`${motivo}\nimport { x } from "y";\n\n\n\n\n${fixo}`, { metodoFixo: true }), []);
});

test("TEST-51: o guarda trata helpers/ como dono do enviar e nenhum spec do repositório ainda o declara", () => {
  const guarda = readFileSync(new URL("./check-specs-helpers.mjs", import.meta.url), "utf8");
  assert.match(guarda, /emHelpers: rel\.startsWith\("e2e\/tests\/helpers\/"\)/);
  let saida = "";
  try {
    saida = execFileSync("git", ["grep", "-n", "const enviar = async (metodo", "--", "e2e/tests"], { encoding: "utf8", cwd: new URL("..", import.meta.url).pathname, stdio: ["ignore", "pipe", "ignore"] });
  } catch {
    // git grep sai com 1 quando não acha nada: é o esperado
  }
  assert.deepEqual(saida.split("\n").filter(Boolean), []);
  // o teto nasceu em zero para o enviar e, desde o TEST-58, não existe mais: o arquivo saiu e o guarda não o lê
  assert.ok(!existsSync(new URL("./check-specs-helpers.teto.json", import.meta.url)));
});

// TEST-52: o cadastro de empresa escrito à mão (as 7 linhas seguidas)
const CADASTRO = (pg = "page", ind = "  ") => [
  `await ${pg}.goto("/cadastro");`,
  `await ${pg}.getByLabel("Nome da empresa").fill("Empresa X");`,
  `await ${pg}.getByLabel("Seu nome").fill("Admin X");`,
  `await ${pg}.getByLabel("E-mail").fill(email);`,
  `await ${pg}.getByLabel("Senha").fill(SENHA);`,
  `await criarContaConfirmada(${pg});`,
  `await fazerDepois(${pg});`,
].map((l) => ind + l);
const CAD = ["cadastro de empresa escrito à mão (7 linhas)"];

test("TEST-52: as 7 linhas do cadastro à mão reprovam, com a linha do goto e com qualquer variável de página", () => {
  assert.deepEqual(nomes(CADASTRO().join("\n")), CAD);
  assert.deepEqual(nomes(CADASTRO("pagePrep", "    ").join("\n")), CAD);
  assert.deepEqual(nomes(CADASTRO("primeira", "").join("\n")), CAD);
  const c = `test("x", async ({ page }) => {\n${CADASTRO().join("\n")}\n  await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");\n});`;
  assert.deepEqual(analisar(c).map((a) => [a.nome, a.linha]), [[CAD[0], 2]]);
});

test("TEST-52: duas cópias no mesmo arquivo são dois achados; o E-mail com { exact: true }, aspas simples e o ponto e vírgula a menos também contam", () => {
  assert.equal(analisar([...CADASTRO(), "  const a = 1;", ...CADASTRO("pg")].join("\n")).length, 2);
  assert.deepEqual(nomes(CADASTRO().join("\n").replace('getByLabel("E-mail")', 'getByLabel("E-mail", { exact: true })')), CAD);
  assert.deepEqual(nomes(CADASTRO().join("\n").replaceAll('"', "'")), CAD);
  assert.deepEqual(nomes(CADASTRO().join("\n").replaceAll(";", "")), CAD);
});

test("TEST-52: o cadastrarEmpresa, o cadastro a que falta um passo, a ordem trocada, a outra variável no meio e o comentário passam", () => {
  assert.deepEqual(nomes(`  await cadastrarEmpresa(page, "X", email, { nome: "Admin X" });`), []);
  const c = CADASTRO();
  assert.deepEqual(nomes(c.slice(0, 6).join("\n")), []); // sem o fazerDepois (cadastro que testa o passo seguinte)
  assert.deepEqual(nomes([c[0], c[3], c[1], c[2], c[4], c[5], c[6]].join("\n")), []); // e-mail antes do nome
  assert.deepEqual(nomes([...c.slice(0, 3), "  await x();", ...c.slice(3)].join("\n")), []); // uma linha de código a mais no meio
  assert.deepEqual(nomes([...c.slice(0, 5), ...CADASTRO("outra").slice(5)].join("\n")), []); // criarContaConfirmada de outra página
  assert.deepEqual(nomes(c.map((l) => "// " + l.trim()).join("\n")), []);
  assert.deepEqual(nomes(`/*\n${c.join("\n")}\n*/`), []);
});

test("TEST-54: uma declaração const/let de uma linha entre os preenchimentos (o e-mail no meio) não esconde o cadastro; duas, ou outra linha, sim", () => {
  const c = CADASTRO();
  for (const pos of [1, 2, 3, 4]) assert.deepEqual(nomes([...c.slice(0, pos), "  const email = `a.${Date.now()}@nitrous.test`;", ...c.slice(pos)].join("\n")).filter((n) => n.startsWith("cadastro")), CAD, `const na posição ${pos}`);
  assert.deepEqual(nomes([...c.slice(0, 3), "  let x: string = \"a\";", ...c.slice(3)].join("\n")), CAD); // let com tipo
  assert.deepEqual(nomes([...c.slice(0, 3), "  const a = 1;", "  const b = 2;", ...c.slice(3)].join("\n")), []); // duas declarações seguidas passam
  assert.deepEqual(nomes([...c.slice(0, 5), "  const a = 1;", ...c.slice(5)].join("\n")), []); // depois da Senha já não conta
  assert.deepEqual(nomes(["  // cadastro:ok variante", ...c.slice(0, 3), "  const a = 1;", ...c.slice(3)].join("\n")), []); // a marca vale
  assert.deepEqual(nomes(c.slice(0, 4).concat("  const a = 1;", c.slice(4)).join("\n")), CAD);
});

test("TEST-52: «// cadastro:ok motivo» acima do goto (até 3 linhas) ou na primeira linha do arquivo libera; sem motivo, não", () => {
  assert.deepEqual(nomes(["  // cadastro:ok testa o próprio cadastro", ...CADASTRO()].join("\n")), []);
  assert.deepEqual(nomes(["  // cadastro:ok variante", "  const a = 1;", "  const b = 2;", ...CADASTRO()].join("\n")), []);
  assert.deepEqual(nomes(["// cadastro:ok o spec inteiro testa o cadastro", "import x from 'y';", "", "", "", ...CADASTRO()].join("\n")), []);
  assert.deepEqual(nomes(["import x from 'y';", "  // cadastro:ok", ...CADASTRO()].join("\n")), CAD); // sem motivo
  assert.deepEqual(nomes(["import x from 'y';", "  // cadastro:ok variante", "  a;", "  b;", "  c;", ...CADASTRO()].join("\n")), CAD); // longe demais
  // a marca de perto vale só para a cópia que ela precede; a da primeira linha vale para o arquivo todo
  assert.equal(analisar([`import x from 'y';`, `// cadastro:ok a primeira`, ...CADASTRO(), "  a;", "  b;", "  c;", "  d;", ...CADASTRO("pg")].join("\n")).length, 1);
  assert.equal(analisar([`// cadastro:ok o spec inteiro`, ...CADASTRO(), "  a;", "  b;", "  c;", "  d;", ...CADASTRO("pg")].join("\n")).length, 0);
});

test("TEST-52: dentro de helpers/ (o dono, `cadastrarEmpresa`) o cadastro à mão não reprova", () => {
  assert.deepEqual(analisar(CADASTRO().join("\n"), { emHelpers: true }), []);
});

test("TEST-54: o teto do cadastro à mão foi a zero e os specs de toque não guardam mais a cópia (o TEST-58 tirou o teto inteiro)", () => {
  // o que vale é o comportamento: nenhum spec do repositório guarda o cadastro de 7 linhas à mão sem a marca
  const raizTeto = new URL("..", import.meta.url).pathname;
  for (const arq of arquivosDe(`${raizTeto}e2e/tests`)) {
    const rel = arq.slice(raizTeto.length);
    if (DONOS.includes(rel)) continue;
    const nomesDoArquivo = analisar(readFileSync(arq, "utf8"), { toque: SPEC_DE_TOQUE.test(rel), emHelpers: rel.startsWith("e2e/tests/helpers/"), arquivo: rel }).map((a) => a.nome);
    assert.ok(!nomesDoArquivo.includes("cadastro de empresa escrito à mão (7 linhas)"), rel);
  }
  // as duas entradas do TEST-37 (e-mail só com o relógio) saíram do teto no TEST-58: agora usam emailUnico (hoje por `cadastrarEmpresaNova`, que o chama em helpers/empresa.ts)
  for (const arq of ["mobile-sessao-recarga", "mobile-sessao-servidor-fora"]) assert.match(readFileSync(`${raizTeto}e2e/tests/${arq}.spec.ts`, "utf8"), /cadastrarEmpresaNova\(\w+, "[^"]+", "(?:sessao|servfora)"\)/, arq);
  // quem testa o próprio cadastro (ou o passo seguinte) fica fora do helper com a marca e o motivo
  const raiz = new URL("..", import.meta.url).pathname;
  for (const arq of ["mobile-config-gerais", "mobile-confirmar-email", "mobile-configurar", "mobile-primeiro-acesso", "mobile-sessao-armazenamento-bloqueado"]) {
    assert.match(readFileSync(`${raiz}e2e/tests/${arq}.spec.ts`, "utf8"), /\/\/\s*cadastro:ok\s+\S/, arq);
  }
});

test("TEST-52: o cadastrarEmpresa confere o título pelo `titulo` (padrão «Admin»)", () => {
  const empresa = readFileSync(new URL("../e2e/tests/helpers/empresa.ts", import.meta.url), "utf8");
  assert.match(empresa, /titulo = "Admin"/);
  assert.match(empresa, /toContainText\(titulo, tempoTitulo \? \{ timeout: tempoTitulo \} : undefined\)/);
});

// TEST-56: o cadastro por token, o get/post/put com o método fixo e o roteiro de banco escritos à mão
const TOKEN = `const r = await cadastrarConfirmado(request, base + "/v1/auth/cadastro?modo=token", { data: { empresa: "X", nome: "Y", email, senha: SENHA } });`;
const CTOKEN = ["cadastro por token escrito à mão"];

test("TEST-56: o cadastro por token (`/v1/auth/cadastro?modo=token`) escrito no spec reprova, com base, sem base e em várias linhas", () => {
  assert.deepEqual(nomes(`  ${TOKEN}`), CTOKEN);
  assert.deepEqual(nomes(`const r = await cadastrarConfirmado(page.request, "/v1/auth/cadastro?modo=token", {\n  data: { empresa: "X" },\n});`), CTOKEN);
  assert.deepEqual(analisar(`import { x } from "y";\n\n${TOKEN}\n${TOKEN}\n`).map((a) => [a.nome, a.linha]), [[CTOKEN[0], 3], [CTOKEN[0], 4]]);
  assert.deepEqual(nomes("const r = await request.post(`${api}/v1/auth/cadastro?modo=token`, { data });"), CTOKEN);
});

test("TEST-56: empresaPorApi, o cadastro por cookie (sem modo=token), o login por token, comentário e o dono (helpers/) passam", () => {
  assert.deepEqual(nomes(`const api = await empresaPorApi(request, { prefixo: "x", empresa: "X", nome: "Y", base }, info);`), []);
  assert.deepEqual(nomes(`const r = await cadastrarConfirmado(page.request, base + "/v1/auth/cadastro", { data });`), []);
  assert.deepEqual(nomes(`const s = await request.post(base + "/v1/auth/login?modo=token", { data: { email, senha } });`), []);
  assert.deepEqual(nomes(`// ${TOKEN}\n/* ${TOKEN} */`), []);
  assert.deepEqual(analisar(TOKEN, { emHelpers: true }), []);
});

test("TEST-56: `// api:ok motivo` na primeira linha, na linha ou até 3 linhas acima libera o cadastro por token; sem motivo, não", () => {
  assert.deepEqual(nomes(`${TOKEN} // api:ok`), CTOKEN);
  assert.deepEqual(nomes(`// api:ok\n${TOKEN}`), CTOKEN);
  assert.deepEqual(nomes(`${TOKEN} // api:ok o spec testa o próprio cadastro`), []);
  assert.deepEqual(nomes(`// api:ok o spec testa o próprio cadastro\n${TOKEN}`), []);
  assert.deepEqual(nomes(`// api:ok o spec testa o próprio cadastro\nimport { x } from "y";\n\n\n\n\n${TOKEN}`), []); // a primeira linha do arquivo vale para o arquivo
  assert.deepEqual(nomes(`import { x } from "y";\n// api:ok o e-mail é fixo\n\n\n${TOKEN}`), []); // 3 linhas acima
  assert.deepEqual(nomes(`import { x } from "y";\n// api:ok o e-mail é fixo\n\n\n\n${TOKEN}`), CTOKEN); // 4 linhas acima já não vale
});

test("TEST-56: o get/post/put com o método fixo e `request.` + `/v1` no corpo reprova (const, let, var, function, async ou não, recuado)", () => {
  const fixo = (c) => funcaoDeApiLocal(c, { metodoFixo: true }).map((a) => a.nome);
  assert.deepEqual(fixo(`const get = async (p: string) => (await request.get(base + "/v1" + p, { headers: h })).json();`), ["get(…) com o método fixo copiado"]);
  assert.deepEqual(fixo(`  const post = async (p: string, data: unknown) => {\n    const x = await request.post("/v1" + p, { headers: h, data });\n    expect(x.ok(), await x.text()).toBeTruthy();\n    return x.json();\n  };`), ["post(…) com o método fixo copiado"]);
  assert.deepEqual(fixo(`let put = async (path: string, data: unknown) => (await page.request.put(\`/v1\${path}\`, { headers, data })).json();`), ["put(…) com o método fixo copiado"]);
  assert.deepEqual(fixo(`var get = (p) => page.request.get("/v1" + p, { headers });`), ["get(…) com o método fixo copiado"]);
  assert.deepEqual(fixo(`async function post(url: string, data: unknown) {\n  const r = await pagePrep.request.post("/v1" + url, { headers: h, data });\n  return r.json();\n}`), ["post(…) com o método fixo copiado"]);
  assert.deepEqual(fixo(`function put(p, data) {\n  return request.put(base + "/v1" + p, { headers: h, data });\n}`), ["put(…) com o método fixo copiado"]);
  // os parâmetros em várias linhas
  assert.deepEqual(fixo(`const post = async (\n  p: string,\n  data: unknown,\n) => {\n  const x = await request.post("/v1" + p, { headers: h, data });\n};`), ["post(…) com o método fixo copiado"]);
  // o analisar a acha, com a linha da declaração, e conta cada declaração
  assert.deepEqual(analisar(`import { x } from "y";\n\nconst get = async (p: string) => (await request.get("/v1" + p, { headers })).json();\nconst post = async (p: string, d: unknown) => (await request.post("/v1" + p, { headers, data: d })).json();\n`).map((a) => [a.nome, a.linha]), [["get(…) com o método fixo copiado", 3], ["post(…) com o método fixo copiado", 4]]);
  // sem o parâmetro, a regra do TEST-59 continua igual: o `const get` sozinho não é achado dela
  assert.deepEqual(funcaoDeApiLocal(`const get = async (p: string) => (await request.get("/v1" + p, { headers })).json();`).map((a) => a.nome), []);
});

test("TEST-56: get/post/put que usam o helper, outro nome, o corpo sem request ou sem /v1, o corpo longe demais, comentário e helpers/ passam", () => {
  const fixo = (c) => funcaoDeApiLocal(c, { metodoFixo: true }).map((a) => a.nome);
  assert.deepEqual(fixo(`const { get, post, put } = await empresaPorApi(request, { prefixo: "x", empresa: "X", nome: "Y" }, info);`), []);
  assert.deepEqual(fixo(`const get = async (p: string) => api.get(p);`), []);
  assert.deepEqual(fixo(`const get = async (p: string) => (await sessao.get(p)).items;`), []);
  assert.deepEqual(fixo(`const listar = async (p: string) => (await request.get("/v1" + p, { headers })).json();`), []);
  assert.deepEqual(fixo(`const get = async (p: string) => (await request.get(base + p, { headers })).json();`), []);
  assert.deepEqual(fixo(`const put = await request.put("/v1/config/mcp", { headers: h, data: {} });`), []);
  assert.deepEqual(fixo(`const post = async (p: string) => {\n  const a = 1;\n  const b = 2;\n  const c = 3;\n  const d = 4;\n  const e = 5;\n  const f = 6;\n  return request.post("/v1" + p);\n};`), []); // o request está a 7 linhas
  assert.deepEqual(fixo(`const post = async (p: string) => {\n  const a = 1;\n  const b = 2;\n  const c = 3;\n  const d = 4;\n  const e = 5;\n  return request.post("/v1" + p);\n};`), ["post(…) com o método fixo copiado"]); // a 6 linhas ainda vale
  assert.deepEqual(fixo(`// const get = async (p: string) => (await request.get("/v1" + p, { headers })).json();\n/* const post = async (p, d) => request.post("/v1" + p, { data: d }); */`), []);
  assert.deepEqual(analisar(`const get = async (p: string) => (await request.get("/v1" + p, { headers })).json();`, { emHelpers: true }), []);
  // o marcador com motivo libera; sem motivo, não
  const decl = `const get = async (p: string) => (await request.get("/v1" + p, { headers })).json();`;
  assert.deepEqual(fixo(`${decl} // api:ok`), ["get(…) com o método fixo copiado"]);
  assert.deepEqual(fixo(`${decl} // api:ok o spec lê o corpo de erro como veio`), []);
  assert.deepEqual(fixo(`// api:ok o spec lê o corpo de erro como veio\n${decl}`), []);
});

test("TEST-56: o enviar(metodo…) do TEST-59 e o get/post/put fixo do TEST-56 vêm do mesmo detector, sem contar a mesma declaração duas vezes", () => {
  const decl = `const post = async (metodo: string, p: string) => request.fetch("/v1" + p, { method: metodo });`;
  assert.deepEqual(funcaoDeApiLocal(decl, { metodoFixo: true }).map((a) => a.nome), ["post(metodo…) copiado"]);
  assert.deepEqual(nomes(decl), ["post(metodo…) copiado"]);
});

const BANCO = "e2e/tests/mobile-banco-novo.spec.ts";
const SEM_ROTEIRO = ["spec de banco sem o roteiro de helpers/banco-api"];

test("TEST-56: um mobile-banco-*.spec.ts que não importa de ./helpers/banco-api reprova; importando, passa", () => {
  const roteiro = `import { expect, test } from "@playwright/test";\ntest("x", async () => {});\n`;
  assert.deepEqual(analisar(roteiro, { arquivo: BANCO }).map((a) => [a.nome, a.linha]), [[SEM_ROTEIRO[0], 1]]);
  assert.deepEqual(analisar(roteiro, { arquivo: "e2e/tests/mobile-banco-novo.spec.ts".replace(/\//g, "\\") }).map((a) => a.nome), SEM_ROTEIRO);
  assert.deepEqual(analisar(`import { empresaDeBanco } from "./helpers/banco-api";\n${roteiro}`, { arquivo: BANCO }), []);
  assert.deepEqual(analisar(`import { empresaDeBanco, CERT_TESTE } from './helpers/banco-api';\n${roteiro}`, { arquivo: BANCO }), []);
  // o import só num comentário não vale
  assert.deepEqual(analisar(`// import { empresaDeBanco } from "./helpers/banco-api";\n${roteiro}`, { arquivo: BANCO }).map((a) => a.nome), SEM_ROTEIRO);
  // outro arquivo, de outro nome, o helper (dono) e a chamada sem arquivo passam
  assert.deepEqual(analisar(roteiro, { arquivo: "e2e/tests/mobile-bancos.spec.ts" }), []);
  assert.deepEqual(analisar(roteiro, { arquivo: "e2e/tests/boletos.spec.ts" }), []);
  assert.deepEqual(analisar(roteiro, { arquivo: BANCO, emHelpers: true }), []);
  assert.deepEqual(analisar(roteiro), []);
  // o marcador com motivo na primeira linha libera; sem motivo, não
  assert.deepEqual(analisar(`// api:ok o banco novo ainda não tem conta\n${roteiro}`, { arquivo: BANCO }), []);
  assert.deepEqual(analisar(`// api:ok\n${roteiro}`, { arquivo: BANCO }).map((a) => a.nome), SEM_ROTEIRO);
});

test("TEST-56: boleto-config, boleto-salvar-config (em qualquer spec) e a rota das formas de pagamento (no mobile-banco-*) reprovam", () => {
  const importa = `import { empresaDeBanco } from "./helpers/banco-api";\n`;
  const cfg = ["configuração do boleto escrita à mão"];
  assert.deepEqual(nomes(`const cfg = page.getByTestId("boleto-config");`), cfg);
  assert.deepEqual(nomes(`await cfg.getByTestId('boleto-salvar-config').click();`), cfg);
  assert.deepEqual(analisar(`const cfg = page.getByTestId("boleto-config");\nawait cfg.getByTestId("boleto-salvar-config").click();\n`, { arquivo: "e2e/tests/boletos.spec.ts" }).map((a) => [a.nome, a.linha]), [[cfg[0], 1], [cfg[0], 2]]);
  assert.deepEqual(analisar(`${importa}const f = await api.get("/financeiro/formas-pagamento");`, { arquivo: BANCO }).map((a) => [a.nome, a.linha]), [["forma de pagamento do banco escrita à mão", 2]]);
  // a rota das formas de pagamento em outro spec é a consulta de sempre
  assert.deepEqual(analisar(`const f = await get("/financeiro/formas-pagamento");`, { arquivo: "e2e/tests/mobile-financeiro.spec.ts" }), []);
  // os outros testids do boleto e o helper (dono) passam
  assert.deepEqual(nomes(`await page.getByTestId("boleto-banco").selectOption("inter");`), []);
  assert.deepEqual(analisar(`const cfg = page.getByTestId("boleto-config");`, { emHelpers: true }), []);
  assert.deepEqual(nomes(`// const cfg = page.getByTestId("boleto-config");`), []);
  assert.deepEqual(nomes(`const cfg = page.getByTestId("boleto-config"); // api:ok o spec testa a tela de configuração do boleto`), []);
});

test("TEST-56: os 5 specs de banco importam o roteiro, só o boletos.spec.ts guarda o boleto-config (com `// api:ok`, em duas linhas) e o teto do TEST-56 saiu no TEST-58", () => {
  const raiz = new URL("..", import.meta.url).pathname;
  for (const arq of ["bradesco", "inter", "itau-c6", "sicoob", "sicredi"]) {
    assert.match(readFileSync(`${raiz}e2e/tests/mobile-banco-${arq}.spec.ts`, "utf8"), /from "\.\/helpers\/banco-api"/, arq);
  }
  // o boletos.spec.ts não se isenta inteiro: cada trecho do boleto-config e o cadastro por token levam a marca, na linha (ou até 3 acima)
  const boletos = readFileSync(`${raiz}e2e/tests/boletos.spec.ts`, "utf8");
  assert.doesNotMatch(boletos.split("\n")[0], /api:ok/);
  assert.match(boletos, /\/\/ api:ok \S[^\n]*\n[^\n]*cadastro\?modo=token/);
  assert.deepEqual(analisar(boletos, { toque: false, arquivo: "e2e/tests/boletos.spec.ts" }), []);
  // sem a marca nas duas linhas do boleto-config o guarda reprova: o spec não é isento
  assert.equal(analisar(boletos.replace(/ ?\/\/ api:ok [^\n]*(?=\n)/g, "").replace(/^ *\/\/ api:ok[^\n]*\n/gm, ""), { toque: false, arquivo: "e2e/tests/boletos.spec.ts" }).filter((a) => a.nome === "configuração do boleto escrita à mão").length, 3);
  // sem teto: nenhum spec do repositório (fora de helpers/) tem achado das regras do TEST-56
  const raizSpecs = `${raiz}e2e/tests`;
  for (const arq of arquivosDe(raizSpecs)) {
    const rel = arq.slice(raiz.length);
    if (DONOS.includes(rel)) continue;
    assert.deepEqual(analisar(readFileSync(arq, "utf8"), { toque: SPEC_DE_TOQUE.test(rel), emHelpers: rel.startsWith("e2e/tests/helpers/"), arquivo: rel }), [], rel);
  }
  for (const arq of ["esqueci-senha", "mobile-confirmar-email", "mobile-console-dono"]) assert.match(readFileSync(`${raiz}e2e/tests/${arq}.spec.ts`, "utf8"), /^\/\/ api:ok \S/, arq);
});

test("no repositório de verdade: nenhuma cópia sem a marca `// api:ok motivo` (não há mais teto)", () => {
  const saida = execFileSync("node", [new URL("./check-specs-helpers.mjs", import.meta.url).pathname], { encoding: "utf8" });
  assert.match(saida, /check-specs-helpers: ok/);
});

// TEST-72: `// data:ok motivo` e `// busca:ok motivo`, com a mesma janela de `// api:ok` (linha, 3 acima, primeira do arquivo)
const DATAS = [
  ["dia(n) copiado", "const dia = (n: number) => somarDias(hoje(), n);"],
  ["dia de hoje em UTC", "const hoje = new Date().toISOString().slice(0, 10);"],
  ["data pelo fuso do computador", "const ano = new Date(1990, 0, 1).getFullYear();"],
  ["dia de hoje por toLocaleDateString(sv-SE)", `const d = x.toLocaleDateString("sv-SE", { timeZone: "America/Sao_Paulo" });`],
];
const BUSCAS = [
  ["busca em folha do toque escrita à mão", `await page.getByRole(toque ? "button" : "textbox", { name: "Cliente", exact: true }).click();`],
  [
    "busca em folha do toque escrita à mão (ternário de dois getByRole)",
    `const campo = toque ? page.getByRole("button", { name: "Cliente" }) : page.getByRole("textbox", { name: "Cliente" });`,
  ],
];

test("TEST-72: cada regra de data reprova sem marcador e passa com `// data:ok motivo` na linha, acima ou na primeira do arquivo", () => {
  for (const [nome, codigo] of DATAS) {
    assert.deepEqual(nomes(codigo), [nome], nome);
    assert.deepEqual(nomes(`${codigo} // data:ok nascimento fixo do teste`), [], nome);
    assert.deepEqual(nomes(`// data:ok nascimento fixo do teste\n${codigo}`), [], nome);
    assert.deepEqual(nomes(`// data:ok nascimento fixo do teste\n\n\n${codigo}`), [], nome); // 3 acima
    assert.deepEqual(nomes(`// data:ok vale o arquivo todo\nimport x from "y";\n\n\n\n\n${codigo}`), [], nome); // primeira linha do arquivo
  }
});

test("TEST-72: a busca em folha e o ternário reprovam sem marcador e passam com `// busca:ok motivo`, com a mesma janela", () => {
  for (const [nome, codigo] of BUSCAS) {
    assert.deepEqual(nomes(codigo), [nome], nome);
    assert.deepEqual(nomes(`${codigo} // busca:ok o spec usa a caixa da folha depois`), [], nome);
    assert.deepEqual(nomes(`// busca:ok o spec usa a caixa da folha depois\n${codigo}`), [], nome);
    assert.deepEqual(nomes(`// busca:ok o spec usa a caixa da folha depois\n\n\n${codigo}`), [], nome);
    assert.deepEqual(nomes(`// busca:ok vale o arquivo todo\nimport x from "y";\n\n\n\n\n${codigo}`), [], nome);
  }
});

test("TEST-72: o marcador sem motivo não vale, o de longe demais também, e cada marcador só libera a sua família", () => {
  const [nomeData, data] = DATAS[1];
  const [nomeBusca, busca] = BUSCAS[0];
  assert.deepEqual(nomes(`${data} // data:ok`), [nomeData]);
  assert.deepEqual(nomes(`// data:ok\n${data}`), [nomeData]);
  assert.deepEqual(nomes(`${busca} // busca:ok`), [nomeBusca]);
  assert.deepEqual(nomes(`import x from "y";\n// data:ok longe demais\n\n\n\n${data}`).filter((n) => n === nomeData), [nomeData]); // 4 acima
  assert.deepEqual(nomes(`import x from "y";\n// busca:ok longe demais\n\n\n\n${busca}`).filter((n) => n === nomeBusca), [nomeBusca]);
  // `data:ok` não libera a busca, `busca:ok` não libera a data, `api:ok` e `cadastro:ok` nenhuma das duas
  assert.ok(nomes(`${busca} // data:ok motivo`).includes(nomeBusca));
  assert.ok(nomes(`${data} // busca:ok motivo`).includes(nomeData));
  assert.ok(nomes(`${data} // api:ok motivo`).includes(nomeData));
  assert.ok(nomes(`${busca} // cadastro:ok motivo`).includes(nomeBusca));
});

test("TEST-72: marcador que não libera nada é achado («sem uso»), na linha da marca; o que libera não é", () => {
  const dataSemUso = "`// data:ok` sem uso: a guarda não acha data pelo fuso do computador aqui";
  const buscaSemUso = "`// busca:ok` sem uso: a guarda não acha busca em folha escrita à mão aqui";
  assert.deepEqual(analisar("const a = 1; // data:ok motivo qualquer").map((a) => [a.nome, a.linha]), [[dataSemUso, 1]]);
  assert.deepEqual(analisar("const a = 1;\n// busca:ok motivo qualquer\nconst b = 2;").map((a) => [a.nome, a.linha]), [[buscaSemUso, 2]]);
  // marca com motivo, mas na família errada: o achado de data continua e o `busca:ok` fica sem uso
  assert.deepEqual(nomes(`${DATAS[2][1]} // busca:ok motivo`), [DATAS[2][0], buscaSemUso]);
  // a marca da primeira linha vale se liberar ao menos um achado do arquivo; sem nenhum, é sem uso
  assert.deepEqual(nomes(`// data:ok vale o arquivo\n${DATAS[0][1]}\n\n\n\n${DATAS[1][1]}`), []);
  assert.deepEqual(nomes(`// data:ok vale o arquivo\nconst a = 1;`), [dataSemUso]);
  // marca sem motivo é só comentário: não vira «sem uso»
  assert.deepEqual(nomes("const a = 1; // data:ok"), []);
});

test("TEST-72: nenhum spec do repositório leva `// data:ok` ou `// busca:ok` ainda (o teto é zero)", () => {
  const raiz = new URL("../", import.meta.url).pathname;
  const com = Array.from(arquivosDe(`${raiz}e2e/tests`)).filter((a) => /\/\/\s*(?:data|busca):ok\b/.test(readFileSync(a, "utf8")));
  assert.deepEqual(com, []);
});

test("DUP-266: chave e xmlNota escritos no spec reprovam, com export/async/arrow; o importado e nomes parecidos passam", () => {
  assert.deepEqual(nomes("function chave(cnpj: string, numero: number) {\n}"), ["chave de NF-e copiada"]);
  assert.deepEqual(nomes("export function xmlNota(numero: number, ym: string) {\n}"), ["xmlNota de NF-e copiada"]);
  assert.deepEqual(nomes("const chave = (cnpj: string, numero: number) => cnpj + numero;"), ["chave de NF-e copiada"]);
  assert.deepEqual(nomes("const xmlNota = async (n: number): Promise<string> => `${n}`;"), ["xmlNota de NF-e copiada"]);
  assert.deepEqual(nomes(`import { chave, xmlNota } from "./helpers/nfe-xml";\nconst k = chave("04221987000125", 1, "2026-11-05");\nconst xml = xmlNota("1", "A", "2", "B", 1, { tpAmb: 1 });`), []);
  assert.deepEqual(nomes("function chaveDeAcesso(cnpj: string) {\n}\nconst xmlNotaFiscal = (n) => n;"), []);
  // helpers/ é o dono: não reprova
  assert.deepEqual(analisar("export function chave(cnpj: string, numero: number) {\n}", { emHelpers: true }), []);
});

test("DUP-266: a linha com <infNFe reprova; `// nfe:ok motivo` (na linha, na primeira ou até 3 acima) libera; marca sem motivo ou sem uso é achado/comentário", () => {
  const xml = "const NFE = `<?xml version=\"1.0\"?>\n<nfeProc><NFe><infNFe Id=\"NFe123\">\n</infNFe></NFe></nfeProc>`;";
  assert.deepEqual(analisar(xml).map((a) => [a.nome, a.linha]), [["XML de NF-e escrito à mão", 2]]);
  assert.deepEqual(nomes(`// nfe:ok compra com vários itens\n${xml}`), []);
  assert.deepEqual(nomes(`// nfe:ok\n${xml}`), ["XML de NF-e escrito à mão"]);
  assert.deepEqual(analisar("const a = 1; // nfe:ok motivo qualquer").map((a) => a.nome), ["`// nfe:ok` sem uso: a guarda não acha XML de NF-e escrito à mão aqui"]);
  assert.deepEqual(analisar(xml, { emHelpers: true }), []);
});

test("DUP-266: o helper aceita as opções e o XML padrão não muda; os specs trocados importam dele e os que ficaram à mão levam a marca com motivo", () => {
  const raiz = new URL("../", import.meta.url).pathname;
  const helper = readFileSync(`${raiz}e2e/tests/helpers/nfe-xml.ts`, "utf8");
  assert.match(helper, /export function chave\(cnpj: string, numero: number, dia: string = DIA_FISCAL\)/);
  assert.match(helper, /export function xmlNota\(emit: string, emitNome: string, dest: string, destNome: string, numero: number, opcoes: OpcoesXmlNota = \{\}\)/);
  for (const opcao of ["dia?", "tpAmb?", "crt?", "tributacao?", "item?", "vICMS?"]) assert.ok(helper.includes(opcao), opcao);
  const contab = readFileSync(`${raiz}e2e/tests/mobile-contabilidade.spec.ts`, "utf8");
  assert.match(contab, /from "\.\/helpers\/nfe-xml"/);
  assert.doesNotMatch(contab, /<infNFe|function chave/);
  const devolucao = readFileSync(`${raiz}e2e/tests/mobile-fiscal-devolucao-automatica.spec.ts`, "utf8");
  assert.match(devolucao, /chave as chaveNfe\b.*from "\.\/helpers\/nfe-xml"/);
  assert.doesNotMatch(devolucao, /baseChave|11 - soma/);
  for (const spec of ["mobile-fiscal-devolucao-automatica", "mobile-compra-xml-armazenamento-bloqueado", "mobile-item-nfe"]) {
    assert.match(readFileSync(`${raiz}e2e/tests/${spec}.spec.ts`, "utf8"), /\/\/ nfe:ok \S/, spec);
  }
});

for (const nome of ["entrar", "apiLogada", "cadastrarEmpresa"]) {
  test(`TEST-28: detecta funções locais de ${nome} e permite o uso compartilhado`, () => {
    for (const fonte of [
      `export const ${nome}: (p: Page) => Promise<void> = async (p: Page) => {}`,
      `let ${nome}: Login = function (p) {}`,
      `var ${nome} = async function (p) {}`,
      `const ${nome} = p => p`,
      `const ${nome} =\n  async (\n    p: Page,\n  ): Promise<void> => {}`,
      // TEST-30: seta genérica e declaração quebrada em linhas
      `const ${nome} = async <T,>(p: T) => {}`,
      `const ${nome} = <T extends Page>(p: T) => p`,
      `const ${nome} = async <T = Page>(p: T) => {}`,
      `const ${nome} = <T extends object = {}>(p: T) => p`,
      `const ${nome} = <T extends (a: string) => void>(f: T) => f`,
      `export const ${nome}: Fn =\n  async <T,>(p: T): Promise<void> => {}`,
      `const ${nome} =\n  async () => {}`,
      `const ${nome}: Fn =\n  function () {}`,
    ]) {
      assert.deepEqual(analisar("\n" + fonte), [{ nome, linha: 2, trecho: fonte.split("\n")[0] }]);
    }
    assert.deepEqual(nomes(`import { ${nome} } from "./helpers/empresa";`), []);
    assert.deepEqual(nomes(`const ${nome}: (p: Page) => Promise<void> = empresa.${nome};`), []);
    assert.deepEqual(nomes(`const ${nome} = (await obterBotao());`), []);
    // TEST-30: chamada na linha de baixo, nome parecido, comentário e texto não são definição
    assert.deepEqual(nomes(`const ${nome} =\n  outraCoisa(page)`), []);
    assert.deepEqual(nomes(`const ${nome} = fabrica<T>(page)`), []);
    assert.deepEqual(nomes(`const ${nome}Na =\n  async <T,>(p: T) => {}`), []);
    assert.deepEqual(nomes(`/* const ${nome} = async <T,>(p: T) => {} */\nconst t = "const ${nome} =\\n async () => {}";`), []);
    assert.deepEqual(nomes(`type ${nome[0].toUpperCase()}${nome.slice(1)}Fn = <T,>(p: T) => void;`), []);
    assert.deepEqual(nomes(`// const ${nome} = async () => {}`), []);
    assert.ok(DONOS.includes("e2e/tests/helpers/empresa.ts"));
  });
}
