import assert from "node:assert/strict";
import test from "node:test";
import { alternarNaLista } from "../src/lib/alternar-na-lista.ts";

// DUP-198: a conta do menu «Colunas» (ui/ColunasMenu.tsx). Node 24 tira os tipos do .ts sozinho.
test("marcar acrescenta no fim; desmarcar tira só a coluna", () => {
  assert.deepEqual(alternarNaLista(["numero", "cliente"], "valor", true), ["numero", "cliente", "valor"]);
  assert.deepEqual(alternarNaLista(["numero", "cliente", "valor"], "cliente", false), ["numero", "valor"]);
});
test("não muda a lista recebida (a tela grava a nova)", () => {
  const antes = ["a", "b"];
  alternarNaLista(antes, "c", true);
  alternarNaLista(antes, "a", false);
  assert.deepEqual(antes, ["a", "b"]);
});
test("desmarcar quem não está marcada deixa a lista igual", () => {
  assert.deepEqual(alternarNaLista(["a"], "z", false), ["a"]);
});
test("a coluna fixa («Nome») fica fora da lista: o menu não a passa para o alternar", () => {
  const visiveis = ["email", "telefone"]; // «Nome» é de `fixas`, nunca entra em `visiveis`
  assert.deepEqual(alternarNaLista(visiveis, "email", false), ["telefone"]);
});
