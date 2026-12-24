import assert from "node:assert/strict";
import test from "node:test";
import { distanciaCurta, kbArquivo, numeroPlano, tamanhoArquivo, usdDeMicro, virgula } from "../src/lib/numeros.ts";

// DUP-43: as expressões antigas (copiadas das telas) são o oráculo; a saída dos helpers tem de ser idêntica.
const VALORES = [0, 999.5, 1000, 1234567.89];

const antigo = {
  plano: (n, c) => n.toFixed(c).replace(".", ","),
  usd: (micro) => `US$ ${(micro / 1_000_000).toFixed(2).replace(".", ",")}`,
  kb: (n) => (n >= 1 << 20 ? `${(n / (1 << 20)).toFixed(1).replace(".", ",")} MB` : `${Math.max(1, Math.round(n / 1024))} KB`),
  kbSo: (b) => `${Math.max(1, Math.round(b / 1024))} KB`,
  dist: (m) => (m >= 1000 ? `${(m / 1000).toFixed(1).replace(".", ",")} km` : `${m} m`),
  volumes: (n) => (Number.isInteger(n) ? String(n) : n.toFixed(3).replace(/0+$/, "").replace(".", ",")),
};

test("numeroPlano: vírgula, sem milhar, igual ao toFixed().replace() antigo", () => {
  for (const v of VALORES) for (const c of [0, 1, 2, 3]) assert.equal(numeroPlano(v, c), antigo.plano(v, c));
  assert.equal(numeroPlano(1234567.89, 2), "1234567,89");
  assert.equal(numeroPlano(0, 2), "0,00");
  // o caso do quadro de entregas: zeros finais saem depois
  for (const n of [0.5, 1.25, 2.0004, 12.345]) assert.equal(numeroPlano(n, 3).replace(/0+$/, ""), n.toFixed(3).replace(/0+$/, "").replace(".", ","));
});

test("usdDeMicro igual ao usd antigo", () => {
  for (const v of [...VALORES, 1_500_000, 123_456_789]) assert.equal(usdDeMicro(v), antigo.usd(v));
  assert.equal(usdDeMicro(1_500_000), "US$ 1,50");
});

test("tamanhoArquivo e kbArquivo iguais ao kb/tamanho antigos", () => {
  for (const v of [...VALORES, 1 << 20, 1.5 * (1 << 20), 1023, 1536]) {
    assert.equal(tamanhoArquivo(v), antigo.kb(v));
    assert.equal(kbArquivo(v), antigo.kbSo(v));
  }
  assert.equal(tamanhoArquivo(1.5 * (1 << 20)), "1,5 MB");
});

test("distanciaCurta igual ao dist antigo", () => {
  for (const v of [...VALORES, 350, 999, 1500]) assert.equal(distanciaCurta(v), antigo.dist(v));
  assert.equal(distanciaCurta(1500), "1,5 km");
});

test("virgula (DUP-74): troca só o primeiro ponto, como o replace antigo e o br.Virgula do Go", () => {
  assert.equal(virgula("12.5"), "12,5");
  assert.equal(virgula("1.234.5"), "1,234.5");
  assert.equal(virgula(""), "");
  assert.equal(virgula("1234"), "1234");
  assert.equal(virgula("-0.75"), "-0,75");
  assert.equal(virgula(String(2.5)), "2,5");
  for (const s of ["12.5", "1.234.5", "", "1234", "0.00", "R$ 3.10"]) assert.equal(virgula(s), s.replace(".", ","));
});
