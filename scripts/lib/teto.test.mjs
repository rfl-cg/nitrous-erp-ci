import { test } from "node:test";
import assert from "node:assert/strict";
import { achatarTeto, chave, compararComTeto, lerTeto } from "./teto.mjs";

const msgs = {
  novo: (k) => `novo ${k}`,
  acima: (k, l, max) => `acima ${k} ${l.length}/${max}`,
  abaixo: (k, l, max) => `abaixo ${k} ${l.length}/${max}`,
  sumiu: (k) => `sumiu ${k}`,
};

test("igual ao teto passa sem aviso", () => {
  assert.deepEqual(compararComTeto({ a: [1, 2] }, { a: { max: 2 } }, msgs), { erros: [], avisos: [] });
});
test("acima do teto reprova", () => {
  assert.deepEqual(compararComTeto({ a: [1, 2, 3] }, { a: { max: 2 } }, msgs).erros, ["acima a 3/2"]);
});
test("abaixo do teto avisa", () => {
  assert.deepEqual(compararComTeto({ a: [1] }, { a: { max: 2 } }, msgs), { erros: [], avisos: ["abaixo a 1/2"] });
});
test("chave do teto sem ocorrência avisa", () => {
  assert.deepEqual(compararComTeto({}, { a: { max: 1 } }, msgs).avisos, ["sumiu a"]);
});
test("arquivo fora da lista: com `novo` reprova com ele; sem `novo` vale teto 0", () => {
  assert.deepEqual(compararComTeto({ b: [1] }, {}, msgs).erros, ["novo b"]);
  const { novo, ...semNovo } = msgs;
  assert.deepEqual(compararComTeto({ b: [1] }, {}, semNovo).erros, ["acima b 1/0"]);
});
test("teto de dois níveis vira plano e lerTeto aceita arquivo ausente", () => {
  assert.deepEqual(achatarTeto({ r: { "x.css": { max: 1 } } }), { [chave("r", "x.css")]: { max: 1 } });
  assert.deepEqual(lerTeto("/nao/existe.json"), {});
});
