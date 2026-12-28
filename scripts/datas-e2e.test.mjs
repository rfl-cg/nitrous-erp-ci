// TEST-44: prova que o dia de e2e/tests/datas.ts (America/Bahia, UTC-3 fixo) é o mesmo dia de America/Sao_Paulo (o fuso do servidor e do
// navegador do E2E) e que `hoje()` não passa para «amanhã» à noite. Rode: node --test scripts/datas-e2e.test.mjs (o Node 24 lê o .ts direto).
import { test } from "node:test";
import assert from "node:assert/strict";
import { diaDe, hoje, somarDias } from "../e2e/tests/datas.ts";

const dia = (tz) => new Intl.DateTimeFormat("sv-SE", { timeZone: tz });

test("Bahia e São Paulo dão o mesmo dia, de 17/02/2019 (fim do horário de verão) a 2030, a cada 15 min", () => {
  const sp = dia("America/Sao_Paulo");
  const ba = dia("America/Bahia");
  let n = 0;
  for (let t = Date.parse("2019-02-17T00:00:00Z"); t < Date.parse("2031-01-01T00:00:00Z"); t += 15 * 60_000) {
    n++;
    const esperado = sp.format(t);
    assert.equal(ba.format(t), esperado, new Date(t).toISOString());
    assert.equal(diaDe(new Date(t)), esperado, new Date(t).toISOString());
  }
  assert.ok(n > 400_000);
});

test("as viradas de 01/01 e de 01/07 caem à 00h de Brasília (03h UTC)", () => {
  for (const [instante, dia] of [["2026-01-01T02:59:59Z", "2025-12-31"], ["2026-01-01T03:00:00Z", "2026-01-01"], ["2026-07-01T02:59:59Z", "2026-06-30"], ["2026-07-01T03:00:00Z", "2026-07-01"]]) {
    assert.equal(diaDe(new Date(instante)), dia, instante);
  }
});

test("hoje() com Date.now às 22h de Brasília continua sendo hoje, não amanhã", () => {
  const original = Date.now;
  try {
    Date.now = () => Date.parse("2026-12-09T22:00:00-03:00"); // 01h do dia 10 em UTC
    assert.equal(hoje(), "2026-12-09");
    assert.equal(somarDias(hoje(), 20), "2026-12-29");
    assert.equal(somarDias(hoje(), -1), "2026-12-08");
    Date.now = () => Date.parse("2026-12-09T23:59:59-03:00");
    assert.equal(hoje(), "2026-12-09");
    Date.now = () => Date.parse("2026-12-10T00:00:00-03:00");
    assert.equal(hoje(), "2026-12-10");
  } finally {
    Date.now = original;
  }
});

test("hoje() não depende do fuso do processo (TZ=UTC e America/Sao_Paulo dão o mesmo)", async () => {
  const { execFileSync } = await import("node:child_process");
  const codigo = `import { hoje } from "./e2e/tests/datas.ts"; Date.now = () => Date.parse("2026-12-09T22:00:00-03:00"); console.log(hoje());`;
  const raiz = new URL("..", import.meta.url).pathname;
  for (const tz of ["UTC", "America/Sao_Paulo", "Asia/Tokyo"]) {
    const saida = execFileSync("node", ["--input-type=module", "-e", codigo], { cwd: raiz, env: { ...process.env, TZ: tz }, encoding: "utf8" });
    assert.equal(saida.trim(), "2026-12-09", tz);
  }
});
