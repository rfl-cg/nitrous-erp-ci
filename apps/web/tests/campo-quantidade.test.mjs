import assert from "node:assert/strict";
import test from "node:test";
import { carregar } from "./offline-ambiente.mjs";

// VU-17: a quantidade digitada no Modo vendedor (vírgula, casas da empresa, vazio e zero) e o «Deixar 8» do aviso de estoque.
// VU-12/VU-04: a «próxima parada» do cartão «Pedido enviado» é a mesma conta de «Visita concluída».

const { CASAS_NA_TELA, limparQuantidade, passoNaFaixa, quantidadeDigitada, quantoDeixar } = await carregar("pages/campo/quantidade-regras.ts");
const { proximaParada } = await carregar("pages/campo/hoje-regras.ts");

test("o campo fica só com dígitos e uma vírgula, nas casas da empresa; o ponto vale como vírgula", () => {
  assert.equal(limparQuantidade("12", 3), "12");
  // o ponto fica enquanto pode ser o de milhar; vale como vírgula quando não pode
  assert.equal(limparQuantidade("2.5", 3), "2.5");
  assert.equal(quantidadeDigitada("2.5", 3), 2.5);
  assert.equal(limparQuantidade("0.5", 3), "0,5");
  assert.equal(limparQuantidade("1.2345", 3), "1,234");
  assert.equal(limparQuantidade("2,", 3), "2,");
  assert.equal(limparQuantidade(",5", 3), ",5");
  assert.equal(limparQuantidade("1,2,34567", 3), "1,234");
  assert.equal(limparQuantidade("-3 un", 3), "3");
  assert.equal(limparQuantidade("123456789", 3), "123456");
  assert.equal(limparQuantidade("", 3), "");
  // sem casas, «1,5» não vira «15»
  assert.equal(limparQuantidade("1,5", 0), "1,");
  assert.equal(quantidadeDigitada(limparQuantidade("1,5", 0), 0), 1);
  assert.equal(quantidadeDigitada(limparQuantidade("2.5", 0), 0), 2);
});

test("«1.000» é mil, também com casas depois da vírgula e sem casas na empresa", () => {
  for (const [digitado, casas, vale] of [["1.000", 3, 1000], ["1.000", 0, 1000], ["12.500", 3, 12500], ["1.000,5", 3, 1000.5], ["100.000", 3, 100000]]) {
    assert.equal(quantidadeDigitada(limparQuantidade(digitado, casas), casas), vale, digitado);
  }
  // tecla a tecla: nada se perde no meio do caminho
  let campo = "";
  for (const tecla of "1.000") campo = limparQuantidade(campo + tecla, 3);
  assert.equal(quantidadeDigitada(campo, 3), 1000);
});

test("seguir digitando (ou apagar) depois de «1.000» não vira 1", () => {
  const digitar = (teclas, casas, campo = "") => {
    for (const tecla of teclas) campo = limparQuantidade(campo + tecla, casas, campo);
    return campo;
  };
  for (const casas of [3, 0]) {
    assert.equal(quantidadeDigitada(digitar("1.0000", casas), casas), 10000);
    assert.equal(quantidadeDigitada(digitar("1.00000", casas), casas), 100000);
    assert.equal(quantidadeDigitada(digitar("2.5000", casas), casas), 25000);
    const mil = digitar("1.000", casas);
    assert.equal(quantidadeDigitada(limparQuantidade(mil.slice(0, -1), casas, mil), casas), 100);
  }
  assert.equal(quantidadeDigitada(digitar("1.000,5", 3), 3), 1000.5);
  // trocar tudo de uma vez não é seguir digitando
  assert.equal(limparQuantidade("2.5", 3, "1.000"), "2.5");
});

test("vazio, zero e só a vírgula não valem como quantidade", () => {
  for (const t of ["", "0", "0,", "0,000", ","]) assert.equal(quantidadeDigitada(t, 3), 0, t);
  assert.equal(quantidadeDigitada("0,5", 3), 0.5);
  assert.equal(quantidadeDigitada(",5", 3), 0.5);
  assert.equal(quantidadeDigitada("20", CASAS_NA_TELA), 20);
});

test("«Deixar N» é o saldo arredondado para baixo; sem saldo não há o que deixar", () => {
  assert.equal(quantoDeixar(8, 3), 8);
  assert.equal(quantoDeixar(2.5, 3), 2.5);
  assert.equal(quantoDeixar(2.9, 0), 2);
  assert.equal(quantoDeixar(0.3, 3), 0.3);
  assert.equal(quantoDeixar(0, 3), 0);
  assert.equal(quantoDeixar(-4, 3), 0);
});

test("próxima parada: a primeira que falta, fora a do cliente em que o vendedor está", () => {
  const p = (cliente_id, extra = {}) => ({ cliente_id, visita_id: null, em_andamento: false, ...extra });
  const rota = [p("a", { visita_id: "v1" }), p("b"), p("c")];
  assert.equal(proximaParada(rota, "b")?.cliente_id, "c");
  assert.equal(proximaParada(rota, "z")?.cliente_id, "b");
  assert.equal(proximaParada(rota)?.cliente_id, "b");
  // a visita em andamento ainda falta
  assert.equal(proximaParada([p("a", { visita_id: "v1", em_andamento: true })])?.cliente_id, "a");
  // última parada, rota toda feita e dia sem rota: sem próxima
  assert.equal(proximaParada([p("a", { visita_id: "v1" }), p("b")], "b"), undefined);
  assert.equal(proximaParada([p("a", { visita_id: "v1" })]), undefined);
  assert.equal(proximaParada([], "a"), undefined);
});

test("«−» e «+» da devolução ficam entre zero e o disponível; em zero o campo esvazia", () => {
  assert.equal(passoNaFaixa("", "3.000", 1), "1");
  assert.equal(passoNaFaixa("1", "3.000", -1), "");
  assert.equal(passoNaFaixa("3", "3.000", 1), "3");
  assert.equal(passoNaFaixa("7", "3.000", -1), "3");
  assert.equal(passoNaFaixa("1,2345", "3.000", -1), "0,2345");
});
