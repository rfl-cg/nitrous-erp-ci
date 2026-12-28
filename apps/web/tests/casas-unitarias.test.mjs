import { test } from "node:test";
import assert from "node:assert/strict";
import { brlUnit } from "../src/lib/format.ts";
import { qtd } from "../src/lib/numeros.ts";

// UX-20: valor unitário e quantidade lidos com as casas de Configurações › Gerais; o padrão (2 e 3) não muda nada.
const semNbsp = (t) => t.replace(/\u00a0/g, " ");

test("brlUnit com o padrão é idêntico ao brl de sempre", () => {
  assert.equal(semNbsp(brlUnit("0.3333")), "R$ 0,33");
  assert.equal(semNbsp(brlUnit("12.5")), "R$ 12,50");
  assert.equal(brlUnit(""), "—");
  assert.equal(brlUnit(undefined, 4), "—");
});

test("brlUnit com 4 e 6 casas mostra até elas, nunca menos de 2", () => {
  assert.equal(semNbsp(brlUnit("0.3333", 4)), "R$ 0,3333");
  assert.equal(semNbsp(brlUnit("12.5", 4)), "R$ 12,50");
  assert.equal(semNbsp(brlUnit("1234.123456", 6)), "R$ 1.234,123456");
  assert.equal(semNbsp(brlUnit("0.3333", 1)), "R$ 0,33", "menos que 2 casas não corta os centavos");
});

test("qtd com 3, 4 e 0 casas", () => {
  assert.equal(qtd("2.5"), "2,5");
  assert.equal(qtd("1.2345"), "1,235", "padrão: 3 casas");
  assert.equal(qtd("1.2345", 4), "1,2345");
  assert.equal(qtd("2.6", 0), "3");
});
