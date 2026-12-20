import assert from "node:assert/strict";
import test from "node:test";
import { plural } from "../src/lib/format.ts";

test("plural: só 1 é singular; 0 e os demais vão no plural", () => {
  assert.equal(plural(1, "produto", "produtos"), "produto");
  assert.equal(plural(0, "produto", "produtos"), "produtos");
  assert.equal(plural(2, "produto", "produtos"), "produtos");
  assert.equal(plural(1000, "dia", "dias"), "dias");
  assert.equal(plural(-1, "dia", "dias"), "dias");
});

test("plural: as frases que mudaram para n = 1 e seguem iguais para os outros", () => {
  const carregados = (n, nome) => `${n} ${plural(n, "produto", "produtos")} de ${nome} ${plural(n, "carregado", "carregados")}`;
  assert.equal(carregados(1, "Fulano"), "1 produto de Fulano carregado");
  assert.equal(carregados(3, "Fulano"), "3 produtos de Fulano carregados");
  const extrato = (l, d) => `${l} ${plural(l, "lançamento", "lançamentos")} em ${d} ${plural(d, "dia", "dias")}`;
  assert.equal(extrato(1, 1), "1 lançamento em 1 dia");
  assert.equal(extrato(5, 1), "5 lançamentos em 1 dia");
  assert.equal(extrato(1, 4), "1 lançamento em 4 dias");
  assert.equal(extrato(12, 4), "12 lançamentos em 4 dias");
});
