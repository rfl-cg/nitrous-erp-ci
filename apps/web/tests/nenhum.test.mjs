import assert from "node:assert/strict";
import { test } from "node:test";
import { nenhum } from "../src/lib/plural.ts";

test("UX-76: «Nenhum»/«Nenhuma» concorda com o artigo do nome", () => {
  assert.equal(nenhum("a", "venda"), "Nenhuma venda");
  assert.equal(nenhum("a", "cotação"), "Nenhuma cotação");
  assert.equal(nenhum("a", "transferência"), "Nenhuma transferência");
  assert.equal(nenhum("a", "contagem de estoque"), "Nenhuma contagem de estoque");
  assert.equal(nenhum("o", "orçamento"), "Nenhum orçamento");
  assert.equal(nenhum("o", "boleto"), "Nenhum boleto");
});
