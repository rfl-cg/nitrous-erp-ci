import assert from "node:assert/strict";
import test from "node:test";
import { barcodeSVG, code128, code128Valores } from "../src/lib/barcode.ts";

// Chave de acesso de exemplo (44 dígitos, inventada para teste; não é de nota real).
const CHAVE = "35201112345678000190550010000012341000012345";

test("Code 128-C: chave de 44 dígitos vira 22 símbolos + início C + verificador + parada", () => {
  assert.equal(CHAVE.length, 44);
  const vals = code128Valores(CHAVE, "C");
  const pares = [];
  for (let i = 0; i < 44; i += 2) pares.push(Number(CHAVE.slice(i, i + 2)));
  assert.deepEqual(vals.slice(0, 1), [105]); // início C
  assert.deepEqual(vals.slice(1, 23), pares); // 22 pares
  // verificador: (105 + Σ valor × posição) mod 103, posições a partir de 1
  const soma = pares.reduce((s, v, i) => s + v * (i + 1), 105);
  assert.equal(vals[23], soma % 103);
  assert.equal(vals[24], 106); // parada
  assert.equal(vals.length, 25);
});

test("Code 128-C: 44 dígitos ocupam 277 módulos (B ocuparia 519)", () => {
  assert.equal(code128(CHAVE, "C").length, 277);
  assert.equal(code128(CHAVE, "B").length, 519);
});

test("Code 128-C: «00» usa início C (211232), símbolo 0 (212222), verificador 2 (222221) e parada (2331112)", () => {
  const esperado = ["211232", "212222", "222221", "2331112"].map((w) => w.split("").map(Number));
  const bits = code128("00", "C");
  const largura = (w) => w.reduce((a, b) => a + b, 0);
  assert.equal(bits.length, esperado.reduce((a, w) => a + largura(w), 0));
  let pos = 0;
  for (const w of esperado) {
    for (let i = 0; i < w.length; i++) {
      const cor = i % 2 ? "0" : "1";
      assert.equal(bits.slice(pos, pos + w[i]), cor.repeat(w[i]));
      pos += w[i];
    }
  }
});

test("Code 128-C recusa texto que não é de pares de dígitos", () => {
  assert.throws(() => code128Valores("123", "C"));
  assert.throws(() => code128Valores("12a4", "C"));
});

test("Code 128-B continua igual para os outros usos (etiquetas)", () => {
  const vals = code128Valores("AB");
  assert.deepEqual(vals, [104, 33, 34, (104 + 33 + 34 * 2) % 103, 106]);
  assert.equal(code128("AB"), code128("AB", "B"));
});

test("SVG da chave em C: barras e largura de 277 módulos + 20 de margem", () => {
  const svg = barcodeSVG(CHAVE, false, "C");
  assert.match(svg, /viewBox="0 0 297 100"/);
  assert.ok(!svg.includes("<text"));
});
