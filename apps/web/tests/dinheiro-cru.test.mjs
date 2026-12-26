import { test } from "node:test";
import assert from "node:assert/strict";
import { brl } from "../src/lib/format.ts";
import { n2 } from "../src/lib/numeros.ts";

// UX-35: o dinheiro que a API devolve («36.00») aparece com vírgula e milhar nas telas que o colavam depois de «R$ »
// (portal do contador, cotação pública, revisão do cadastro de cliente, liberação do gerente, reajuste de preços,
// paleta de comandos, agenda). `brl` já traz o «R$»; `n2` entra quando o «R$ » está na frase.
const semNbsp = (t) => t.replace(/ /g, " ");

test("brl: «36.00» vira «R$ 36,00», com milhar e centavos", () => {
  assert.equal(semNbsp(brl("36.00")), "R$ 36,00");
  assert.equal(semNbsp(brl("1234.5")), "R$ 1.234,50");
  assert.equal(semNbsp(brl("1234567.89")), "R$ 1.234.567,89");
  assert.equal(semNbsp(brl("0.00")), "R$ 0,00");
  assert.equal(brl(undefined), "—");
  assert.equal(brl(""), "—");
});

test("«R$ » + n2: texto da API e texto digitado dão o mesmo número brasileiro", () => {
  assert.equal(`R$ ${n2("36.00")}`, "R$ 36,00");
  assert.equal(`R$ ${n2("1234.50")}`, "R$ 1.234,50");
  assert.equal(`R$ ${n2("1500")}`, "R$ 1.500,00");
  assert.equal(`R$ ${n2("1.500,5")}`, "R$ 1.500,50", "limite digitado no cadastro, com milhar");
  assert.equal(`R$ ${n2("12,50")}`, "R$ 12,50", "preço digitado na cotação");
  assert.equal(n2("abc"), "", "texto que não é número não vira «NaN»");
});
