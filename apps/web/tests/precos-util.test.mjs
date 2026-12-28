import assert from "node:assert/strict";
import test from "node:test";
import { brlCentavos, centavosDe, difPct, textoCentavos, usd } from "../src/pages/precos/util.ts"; // ".ts" explícito: o Node 24 carrega o TypeScript direto.

// TEST-104: leitura e exibição de preços em centavos do monitor de preços (pages/precos/util.ts).
// Valores esperados escritos à mão (conta de cabeça em reais/centavos), não vindos do código testado.
const NBSP = " ";

test("centavosDe: vírgula decimal, milhar com ponto, «R$» e espaços", () => {
  for (const [texto, esperado] of [
    ["12,50", 1250], ["1.234,5", 123450], ["1,99", 199], ["0,29", 29], ["0,05", 5], ["0", 0], ["7", 700],
    ["R$ 1.234,50", 123450], ["R$12,50", 1250], [" 3,10 ", 310], ["1.234.567,89", 123456789], ["-1,50", -150],
    ["1.99", 199], ["19.90", 1990],
  ]) assert.equal(centavosDe(texto), esperado, JSON.stringify(texto));
});

test("centavosDe: texto que não é número vira NaN", () => {
  for (const texto of ["", "   ", "abc", "R$", "R$ ", "1,2,3", "12 x", "--1"]) assert.ok(Number.isNaN(centavosDe(texto)), JSON.stringify(texto));
});

test("textoCentavos: centavos → texto do campo de edição (vírgula, 2 casas, sem milhar)", () => {
  for (const [c, esperado] of [[199, "1,99"], [5, "0,05"], [0, "0,00"], [100, "1,00"], [123450, "1234,50"], [-150, "-1,50"]]) assert.equal(textoCentavos(c), esperado, String(c));
});

test("centavosDe(textoCentavos(c)) devolve c (ida e volta do campo de edição)", () => {
  for (const c of [0, 1, 5, 29, 99, 100, 199, 1250, 123450, 99999999]) assert.equal(centavosDe(textoCentavos(c)), c, String(c));
});

test("difPct: pontos-base → percentual com sinal, 1 casa e vírgula", () => {
  assert.equal(difPct(null), "—");
  assert.equal(difPct(undefined), "—");
  assert.equal(difPct(0), "0,0%", "zero sem sinal");
  for (const [bp, esperado] of [[2510, "+25,1%"], [100, "+1,0%"], [50, "+0,5%"], [-150, "-1,5%"], [-2000, "-20,0%"], [123456, "+1234,6%"]]) assert.equal(difPct(bp), esperado, String(bp));
});

test("brlCentavos e usd: moeda dos centavos e dos micro-dólares", () => {
  assert.equal(brlCentavos(199), `R$${NBSP}1,99`);
  assert.equal(brlCentavos(123450), `R$${NBSP}1.234,50`);
  assert.equal(brlCentavos(0), `R$${NBSP}0,00`);
  assert.equal(brlCentavos(null), "—");
  assert.equal(brlCentavos(undefined), "—");
  assert.equal(usd(3_120_000), "US$ 3,12");
  assert.equal(usd(0), "US$ 0,00");
  assert.equal(usd(1_000_000), "US$ 1,00");
  assert.equal(usd(12_345_600), "US$ 12,35");
  assert.equal(usd(4_999), "US$ 0,00", "abaixo de meio centavo");
});
