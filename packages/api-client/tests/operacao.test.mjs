import assert from "node:assert/strict";
import { test } from "node:test";
import { marcarOperacao } from "../src/operacao.ts";

const marcar = (init) => {
  const h = new Headers(init);
  marcarOperacao(h);
  return h.get("X-Request-Id");
};

test("cada chamada ganha um código novo", () => {
  assert.match(marcar(), /^[0-9a-f-]{36}$/);
  assert.notEqual(marcar(), marcar());
});

test("a fila do aparelho repete o código junto com a Idempotency-Key", () => {
  assert.equal(marcar({ "Idempotency-Key": "rascunho-1" }), "rascunho-1");
});

test("chave fora da regra do servidor não vira código; quem já tem não muda", () => {
  assert.match(marcar({ "Idempotency-Key": "a b" }), /^[0-9a-f-]{36}$/);
  assert.equal(marcar({ "X-Request-Id": "abc" }), "abc");
});
