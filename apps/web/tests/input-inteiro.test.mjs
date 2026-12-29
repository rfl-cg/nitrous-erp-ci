import assert from "node:assert/strict";
import test from "node:test";
import { inteiroDoTexto, textoInteiro } from "../src/lib/format.ts";

// UX-21: a leitura do `InputInteiro` (ui/ui.tsx). O campo guarda o texto digitado e manda ao pai `inteiroDoTexto(texto)`;
// `digita` repete o que o componente faz a cada tecla: filtra o texto e calcula o valor que o pai recebe.
const digita = (texto, limites = {}) => {
  const t = textoInteiro(texto, limites.min !== undefined && limites.min < 0);
  return { texto: t, valor: inteiroDoTexto(t, limites) };
};

test("digitar: só dígitos ficam no texto", () => {
  assert.deepEqual(digita("3"), { texto: "3", valor: 3 });
  assert.deepEqual(digita("12a"), { texto: "12", valor: 12 });
  assert.deepEqual(digita("007"), { texto: "007", valor: 7 });
  assert.deepEqual(digita("1,5"), { texto: "15", valor: 15 });
});

test("apagar o «1» e digitar «3» dá «3», não «13» (vazio continua vazio no texto)", () => {
  const lim = { min: 1, max: 99, vazio: 1 };
  const apagado = digita("", lim);
  assert.equal(apagado.texto, ""); // o texto não volta a «1»
  assert.equal(apagado.valor, 1); // o pai fica com o padrão de antes (o `|| 1`)
  assert.deepEqual(digita(apagado.texto + "3", lim), { texto: "3", valor: 3 });
});

test("vazio sem `vazio` vale null; com `vazio`, o padrão", () => {
  assert.equal(inteiroDoTexto(""), null);
  assert.equal(inteiroDoTexto("", { vazio: 0 }), 0);
  assert.equal(inteiroDoTexto("", { min: 1, vazio: 7 }), 7);
});

test("min e max: o valor é ajustado ao limite, o texto fica como digitado até sair do campo", () => {
  const lim = { min: 1, max: 99, vazio: 1 };
  assert.deepEqual(digita("500", lim), { texto: "500", valor: 99 });
  assert.deepEqual(digita("0", lim), { texto: "0", valor: 1 });
  assert.equal(inteiroDoTexto("99", lim), 99);
  assert.equal(inteiroDoTexto("1", lim), 1);
  assert.equal(inteiroDoTexto("1000", { min: 1, max: 999 }), 999);
});

test("colar texto: sobra só o número", () => {
  assert.deepEqual(digita(" 1.234 "), { texto: "1234", valor: 1234 });
  assert.deepEqual(digita("abc"), { texto: "", valor: null });
  assert.deepEqual(digita("12 dias", { min: 0, max: 365, vazio: 0 }), { texto: "12", valor: 12 });
  assert.deepEqual(digita("-7", { min: 0, max: 30, vazio: 0 }), { texto: "0", valor: 0 }); // sem negativo, colar «-7» vira 0 (não troca o sinal)
});

test("negativo: «-» só no começo e só com min < 0", () => {
  const lim = { min: -60, max: 365, vazio: 0 };
  assert.deepEqual(digita("-", lim), { texto: "-", valor: 0 }); // só o sinal ainda vale o vazio
  assert.deepEqual(digita("-5", lim), { texto: "-5", valor: -5 });
  assert.deepEqual(digita("-90", lim), { texto: "-90", valor: -60 });
  assert.deepEqual(digita("5-", lim), { texto: "5", valor: 5 });
  assert.deepEqual(digita("--3", lim), { texto: "-3", valor: -3 });
  assert.equal(textoInteiro("-5"), "0");
  assert.equal(textoInteiro(null), "");
});
