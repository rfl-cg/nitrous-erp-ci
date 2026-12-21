import assert from "node:assert/strict";
import test from "node:test";
import { cabe, ehTamanho, tamanhoEfetivo, vizinho } from "../src/lib/tamanho-tela.ts";

// A-01: o limite por aparelho do Tamanho da tela (a largura efetiva, janela ÷ zoom, nunca abaixo de 320 px).
test("computador e tablet aceitam os seis tamanhos", () => {
  for (const largura of [1920, 1366, 1180, 1024, 820]) for (const t of [90, 100, 110, 125, 150, 175]) assert.equal(tamanhoEfetivo(t, largura), t, `${t}% em ${largura}`);
});

test("celular limita ao que cabe e não muda o valor pedido", () => {
  assert.equal(tamanhoEfetivo(175, 390), 110);
  assert.equal(tamanhoEfetivo(150, 360), 110);
  assert.equal(tamanhoEfetivo(125, 390), 110);
  assert.equal(tamanhoEfetivo(110, 360), 110);
  assert.equal(tamanhoEfetivo(100, 360), 100);
  assert.equal(tamanhoEfetivo(90, 360), 90);
  assert.equal(tamanhoEfetivo(175, 600), 175); // 600 / 1,75 = 342 px
  assert.equal(tamanhoEfetivo(175, 500), 150); // 500 / 1,75 = 285 < 320; 500 / 1,5 = 333
});

test("valor fora da lista vale 100%", () => {
  assert.equal(tamanhoEfetivo(130, 1366), 100);
  assert.equal(tamanhoEfetivo(NaN, 1366), 100);
  assert.equal(ehTamanho(125), true);
  assert.equal(ehTamanho(200), false);
});

test("menores que 100% sempre cabem; os atalhos pulam o que não cabe e param nas pontas", () => {
  assert.equal(cabe(90, 200), true);
  assert.equal(cabe(125, 390), false);
  assert.equal(vizinho(100, 1, 390), 110);
  assert.equal(vizinho(110, 1, 390), 110); // 125% não cabe em 390
  assert.equal(vizinho(100, -1, 390), 90);
  assert.equal(vizinho(90, -1, 390), 90);
  assert.equal(vizinho(175, 1, 1366), 175);
  assert.equal(vizinho(150, 1, 1366), 175);
});
