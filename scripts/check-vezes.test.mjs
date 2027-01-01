// Testa o scripts/check-vezes.mjs com código sintético bom e ruim. Rode: node --test scripts/check-vezes.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { analisar } from "./check-vezes.mjs";

test("quantidade × preço ou nome reprova, com a linha certa", () => {
  assert.deepEqual(analisar("const a = 1;\n<small>{q} un × {brl(v)}</small>").map((a) => a.linha), [2]);
  assert.equal(analisar("<small>{h.vezes}×</small>").length, 1);
  assert.equal(analisar("const t = `${a.quantidade}× ${a.item_nome}`;").length, 1);
  assert.equal(analisar('<button aria-label="Fechar">×</button>').length, 1);
  assert.equal(analisar("<span>{q} &times; {v}</span>").length, 1);
});

test("medida e comentário não contam", () => {
  assert.deepEqual(analisar('{ nome: "A4 · 21 por folha (63,5 × 38,1 mm)" }'), []);
  assert.deepEqual(analisar("<dt>Dimensões (L×A×C)</dt>"), []);
  assert.deepEqual(analisar("`${l} × ${a} × ${c} cm`"), []);
  assert.deepEqual(analisar("const v = 1; // centavos × escala\n/* 2 × 3 */\n{/* 4 × 5 */}"), []);
});
