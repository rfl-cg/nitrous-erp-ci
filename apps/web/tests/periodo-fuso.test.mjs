import assert from "node:assert/strict";
import test from "node:test";
import { dataLocal, hojeISO, mesDe, periodoDoMes } from "../src/lib/datas.ts"; // ".ts" explícito: o Node 24 carrega o TypeScript direto.

// ROB-152: o período inicial das listas (periodoDoMes) parte do dia de Brasília, o mesmo do atalho «Este mês»,
// e não do fuso do aparelho (que `mesDe(new Date())` usava).

const TZ_ORIGINAL = process.env.TZ;
test.afterEach(() => {
  if (TZ_ORIGINAL === undefined) delete process.env.TZ;
  else process.env.TZ = TZ_ORIGINAL;
});

// Instante fixo + fuso do aparelho; devolve o que a lista abre e o que o atalho «Este mês» marca.
function abrir(t, instante, tz) {
  process.env.TZ = tz;
  t.mock.timers.enable({ apis: ["Date"], now: new Date(instante).getTime() });
  const h = hojeISO();
  return { inicial: periodoDoMes(), atalho: periodoDoMes(0, h), aparelho: mesDe(new Date()), brasilia: h };
}

const CASOS = [
  // 30/11 09:00 em Brasília; já é 01/12 01:00 em Auckland (UTC+13): o aparelho está um mês à frente.
  ["aparelho à frente na virada do mês (Auckland)", "2026-11-30T12:00:00Z", "Pacific/Auckland", "2026-11-30", "Novembro de 2026"],
  // 01/12 00:30 em Brasília; ainda 30/11 em Honolulu (UTC-10): o aparelho está um mês atrás.
  ["aparelho atrás na virada do mês (Honolulu)", "2026-12-01T03:30:00Z", "Pacific/Honolulu", "2026-12-01", "Dezembro de 2026"],
  // 22:00 de 31/12 em Brasília; 01:00 de 01/01 em UTC: aparelho em outro ano.
  ["virada do ano com o aparelho em UTC", "2027-01-01T01:00:00Z", "UTC", "2026-12-31", "Dezembro de 2026"],
  // Mesmo fuso: nada muda.
  ["aparelho em Brasília", "2026-12-17T15:00:00Z", "America/Sao_Paulo", "2026-12-17", "Dezembro de 2026"],
];

for (const [nome, instante, tz, dia, rotulo] of CASOS) {
  test(`período inicial = atalho «Este mês», ${nome}`, (t) => {
    const r = abrir(t, instante, tz);
    assert.equal(r.brasilia, dia);
    assert.deepEqual(r.inicial, r.atalho);
    assert.equal(r.inicial.rotulo, rotulo);
    assert.equal(r.inicial.de, `${dia.slice(0, 7)}-01`);
  });
}

test("o defeito existia: mesDe(new Date()) fora de Brasília cai em outro mês", (t) => {
  for (const [, instante, tz, , rotulo] of CASOS.slice(0, 3)) {
    const r = abrir(t, instante, tz);
    assert.notEqual(r.aparelho.rotulo, rotulo, `${tz}: o aparelho (${dataLocal(new Date())}) discorda de Brasília`);
    assert.notDeepEqual(r.aparelho, r.atalho);
    t.mock.timers.reset();
  }
});

test("periodoDoMes desloca meses a partir do dia de Brasília e acompanha o ano", (t) => {
  abrir(t, "2027-01-01T01:00:00Z", "UTC"); // Brasília ainda é 31/12/2026
  assert.deepEqual(periodoDoMes(1), { de: "2027-01-01", ate: "2027-01-31", rotulo: "Janeiro de 2027" });
  assert.deepEqual(periodoDoMes(-1), { de: "2026-11-01", ate: "2026-11-30", rotulo: "Novembro de 2026" });
});
