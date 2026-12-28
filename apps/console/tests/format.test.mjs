import assert from "node:assert/strict";
import test from "node:test";
import { brl, pct, usd } from "../src/format.ts";

// QUAL-15: os formatos do console (format.ts) com o texto que a tela mostra (pt-BR, sem trocar o ponto por vírgula à mão).
test("pct(n, 1) mostra uma casa decimal com vírgula e o sinal de %", () => {
  assert.equal(pct(12.345, 1), "12,3%");
  assert.equal(pct(0, 1), "0,0%");
  assert.equal(pct(100, 1), "100,0%");
});

test("brl: prefixo R$, milhar com ponto e centavos com vírgula", () => {
  assert.equal(brl(1234.5), "R$ 1.234,50");
  assert.equal(brl(0), "R$ 0,00");
  assert.equal(brl(7.9), "R$ 7,90");
});

test("usd: prefixo US$ e duas casas com vírgula", () => {
  assert.equal(usd(1.23), "US$ 1,23");
  assert.equal(usd(0), "US$ 0,00");
  assert.equal(usd(1234.5), "US$ 1.234,50");
});
