import assert from "node:assert/strict";
import { test } from "node:test";
import { mesComTeto } from "../src/lib/mes-com-teto.ts";

test("«Mês passado» e «Este mês», do primeiro ao último dia", () => {
  assert.deepEqual(mesComTeto(0, undefined, "2026-12-15"), { de: "2026-12-01", ate: "2026-12-31" });
  assert.deepEqual(mesComTeto(-1, undefined, "2026-12-15"), { de: "2026-11-01", ate: "2026-11-30" });
});

test("virada de ano", () => {
  assert.deepEqual(mesComTeto(-1, undefined, "2027-01-01"), { de: "2026-12-01", ate: "2026-12-31" });
  assert.deepEqual(mesComTeto(0, undefined, "2027-01-01"), { de: "2027-01-01", ate: "2027-01-31" });
  assert.deepEqual(mesComTeto(-1, "2027-01-01", "2027-01-01"), { de: "2026-12-01", ate: "2026-12-31" });
  assert.deepEqual(mesComTeto(0, "2027-01-01", "2027-01-01"), { de: "2027-01-01", ate: "2027-01-01" });
});

test("fevereiro de ano bissexto", () => {
  assert.deepEqual(mesComTeto(-1, undefined, "2028-03-10"), { de: "2028-02-01", ate: "2028-02-29" });
});

test("o teto corta só o fim que passa dele", () => {
  assert.equal(mesComTeto(0, "2026-12-15", "2026-12-15").ate, "2026-12-15");
  assert.equal(mesComTeto(0, "2026-12-31", "2026-12-31").ate, "2026-12-31");
  assert.equal(mesComTeto(-1, "2026-12-15", "2026-12-15").ate, "2026-11-30");
});
