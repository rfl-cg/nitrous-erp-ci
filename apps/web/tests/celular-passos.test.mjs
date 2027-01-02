import assert from "node:assert/strict";
import test from "node:test";
import { passoAlcancavel, primeiraFalta } from "../src/ui/celular/passos.ts"; // ".ts" explícito: o Node 24 carrega o TypeScript direto.

test("a pendência é a primeira, na ordem dos campos", () => {
  const exigencias = [{ falta: false, texto: "a" }, { falta: true, texto: "b" }, { falta: true, texto: "c" }];
  assert.equal(primeiraFalta(exigencias).texto, "b");
  assert.equal(primeiraFalta([{ falta: false, texto: "a" }]), undefined);
});

test("voltar é livre; avançar para antes da primeira etapa pendente", () => {
  assert.equal(passoAlcancavel([false, true, false], 2, 0), 0);
  assert.equal(passoAlcancavel([false, false, false], 0, 2), 2);
  assert.equal(passoAlcancavel([false, true, false], 0, 2), 1);
  assert.equal(passoAlcancavel([true, false, false], 0, 2), 0);
});

test("o destino fica dentro das etapas que existem", () => {
  assert.equal(passoAlcancavel([false, false], 0, 9), 1);
  assert.equal(passoAlcancavel([false, false], 1, -3), 0);
});
