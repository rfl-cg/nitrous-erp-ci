import assert from "node:assert/strict";
import test from "node:test";
import { DISTANCIA_FECHAR, RESISTENCIA, deslocamento, deveFechar, velocidade } from "../src/ui/celular/arrasto.ts"; // ".ts" explícito: o Node 24 carrega o TypeScript direto.

test("para baixo a folha anda com o dedo; para cima ela resiste", () => {
  assert.equal(deslocamento(120), 120);
  assert.equal(deslocamento(0), 0);
  assert.equal(deslocamento(-100), -100 * RESISTENCIA);
});

test("a velocidade considera só o fim do movimento", () => {
  const amostras = [{ y: 0, t: 0 }, { y: 10, t: 500 }, { y: 40, t: 550 }, { y: 70, t: 580 }];
  assert.equal(velocidade(amostras, 580), (70 - 10) / 80);
});

test("dedo parado antes de soltar não arremessa a folha", () => {
  assert.equal(velocidade([{ y: 0, t: 0 }, { y: 60, t: 20 }], 400), 0);
  assert.equal(velocidade([{ y: 60, t: 20 }], 20), 0);
  assert.equal(velocidade([{ y: 0, t: 5 }, { y: 9, t: 5 }], 5), 0);
});

test("fecha pela distância ou pela velocidade", () => {
  assert.equal(deveFechar(DISTANCIA_FECHAR + 1, 0, 600), true);
  assert.equal(deveFechar(DISTANCIA_FECHAR - 1, 0, 600), false);
  assert.equal(deveFechar(40, 0.9, 600), true, "puxão curto e rápido");
  assert.equal(deveFechar(40, 0.2, 600), false);
});

test("folha baixa fecha com metade da altura", () => {
  assert.equal(deveFechar(110, 0, 200), true);
  assert.equal(deveFechar(90, 0, 200), false);
});

test("quem voltou o dedo para cima desistiu de fechar, e folha acima do lugar nunca fecha", () => {
  assert.equal(deveFechar(300, -0.4, 600), false);
  assert.equal(deveFechar(-20, 2, 600), false);
  assert.equal(deveFechar(0, 2, 600), false);
});
