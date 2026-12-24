import assert from "node:assert/strict";
import test from "node:test";
import { analisar } from "./check-e2e-data.mjs";

const linhas = (fonte) => analisar(fonte).usos.map((u) => u.linha);

test("pega new Date(), Date() e Date.now() que vira data", () => {
  assert.deepEqual(linhas("a\nconst x = new Date().toISOString();"), [2]);
  assert.deepEqual(linhas("const x = Date();"), [1]);
  assert.deepEqual(linhas("new Date(Date.now() - 3 * 3600_000)"), [1]);
  assert.deepEqual(linhas("const d = Date.now() % 90;"), [1]);
  assert.deepEqual(linhas("const x = `<dh>${new Date().toISOString()}</dh>`;"), [1]);
  assert.deepEqual(linhas('const x = `<a v="${new Date().getFullYear()}"/>`;'), [1]);
});

test("new Date com argumento passa", () => {
  assert.deepEqual(linhas('new Date("2026-12-10T12:00:00Z"); new Date(hoje + "T12:00:00Z"); new Date(t).toISOString()'), []);
});

test("Date.now() só de sufixo único passa", () => {
  assert.deepEqual(linhas("const s = Date.now().toString(36);"), []);
  assert.deepEqual(linhas("const n = `9${String(Date.now()).slice(-8)}`;"), []);
  assert.deepEqual(linhas("const e = `a.${Date.now()}@nitrous.test`;"), []);
  assert.deepEqual(linhas("const v = `${Date.now() + 86_400_000}`;"), [1]);
});

test("pega os auxiliares de hoje, inclusive com apelido", () => {
  assert.deepEqual(linhas('import { hoje } from "./datas";\nf({ data: hoje() });'), [2]);
  assert.deepEqual(linhas('import { hoje as dia, somarDias } from "./datas";\nconst a = dia();\nconst b = somarDias(a, 1);'), [2]);
  assert.deepEqual(linhas('import { diaDoMes as d } from "../datas";\nd(8); competenciaAtual(); fimDoMes();'), [2, 2, 2]);
  assert.deepEqual(linhas("const x = hojeBR();"), [1]);
  assert.deepEqual(linhas('import { hojeISO, xmlNota } from "./helpers/nfe-xml";\nconst d = hojeISO.slice(0, 10);'), [2]);
});

test("variável, definição, método e texto com o nome hoje passam", () => {
  assert.deepEqual(linhas("const hoje = '2026-12-10';\nf({ data: hoje, v: hoje.slice(0, 7) });"), []);
  assert.deepEqual(linhas("function hojeBR() { return 1; }"), []);
  assert.deepEqual(linhas("x.hoje(); obj.Date.now();"), []);
  assert.deepEqual(linhas('test("a venda de hoje() aparece", () => {}); // hoje()\n/* new Date() */'), []);
  assert.deepEqual(linhas('const hojeISO = "2026-12-10"; f(hojeISO);'), []);
});

test("data-real com motivo libera a linha ou a de baixo; sem motivo não vale", () => {
  assert.deepEqual(linhas("const a = hoje(); // data-real: vence amanhã, mesma base"), []);
  assert.deepEqual(linhas("// data-real: vence amanhã, mesma base\nconst a = hoje();\nconst b = hoje();"), [3]);
  assert.deepEqual(linhas("const a = 1; // data-real: só esta\nconst b = hoje();"), [2]);
  const r = analisar("const a = hoje(); // data-real:");
  assert.deepEqual(r.usos.map((u) => u.linha), [1]);
  assert.deepEqual(r.semMotivo, [1]);
});

test("data-real-arquivo libera o arquivo, com motivo", () => {
  assert.deepEqual(linhas("// data-real-arquivo: agenda é toda relativa\nhoje();\nDate.now();"), []);
  assert.deepEqual(analisar("// data-real-arquivo:\nhoje();").semMotivo, [1]);
});

test("relógio fixado libera o arquivo; install() sem hora não", () => {
  assert.deepEqual(linhas('await page.clock.setFixedTime(new Date("2026-12-10T12:00:00-03:00"));\nhoje();'), []);
  assert.deepEqual(linhas('await page.clock.install({ time: new Date("2026-12-10") });\nhoje();'), []);
  assert.deepEqual(linhas("await page.clock.install();\nhoje();"), [2]);
  assert.deepEqual(linhas("// page.clock.setFixedTime(x)\nhoje();"), [2]);
});

test("chamada em várias linhas conta na linha em que começa", () => {
  assert.deepEqual(linhas("const d = new Date(\n);"), [1]);
  assert.deepEqual(linhas("new Date(\n  Date.now() + prazo,\n);"), [2]);
});

test("texto de template não conta, nem com template dentro de template; o `${…}` conta", () => {
  assert.deepEqual(linhas("test(`o Date.now() e hoje() aparecem`, f);"), []);
  assert.deepEqual(linhas('const a = `x ${b ? `y` : "z"} Date.now() new Date()`;'), []);
  assert.deepEqual(linhas("const a = `x ${b ? `em ${hoje()}` : ``}`;"), [1]);
});

test("cronômetro e prazo de espera passam; o mesmo início virando data não", () => {
  assert.deepEqual(linhas("let t = Date.now();\nawait x();\nr = Date.now() - t;\nt = Date.now();"), []);
  assert.deepEqual(linhas("const fim = Date.now() + limiteMs;\nwhile (Date.now() < fim) {}\nconst resta = fim - Date.now();"), []);
  assert.deepEqual(linhas("const agora = Date.now();\nconst idade = Date.now() - agora;\nconst d = new Date(agora - 3600_000);"), [1, 2]);
  assert.deepEqual(linhas("const agora = Date.now();\nf(agora - 3600_000);"), [1]);
  assert.deepEqual(linhas("const prazo = Date.now() - 30 * dia;"), [1]);
});

test("relógio fixado na data real não libera", () => {
  assert.deepEqual(linhas("await page.clock.setFixedTime(new Date());\nhoje();"), [1, 2]);
  assert.deepEqual(linhas("await page.clock.install({ time: Date.now() });\nhoje();"), [1, 2]);
});
