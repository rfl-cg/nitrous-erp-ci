import assert from "node:assert/strict";
import test from "node:test";
import { carregar } from "./offline-ambiente.mjs";

// VU-17: a quantidade digitada no Modo vendedor (vírgula, casas da empresa, vazio e zero) e o «Deixar 8» do aviso de estoque.
// VU-12/VU-04: a «próxima parada» do cartão «Pedido enviado» é a mesma conta de «Visita concluída».

const { CASAS_NA_TELA, limparQuantidade, quantidadeDigitada, quantoDeixar } = await carregar("pages/campo/quantidade-regras.ts");
const { proximaParada } = await carregar("pages/campo/hoje-regras.ts");

test("o campo fica só com dígitos e uma vírgula, nas casas da empresa; o ponto vale como vírgula", () => {
  assert.equal(limparQuantidade("12", 3), "12");
  assert.equal(limparQuantidade("2.5", 3), "2,5");
  assert.equal(limparQuantidade("2,", 3), "2,");
  assert.equal(limparQuantidade(",5", 3), ",5");
  assert.equal(limparQuantidade("1,2,34567", 3), "1,234");
  assert.equal(limparQuantidade("-3 un", 3), "3");
  assert.equal(limparQuantidade("123456789", 3), "123456");
  assert.equal(limparQuantidade("", 3), "");
  // sem casas, «1,5» não vira «15»
  assert.equal(limparQuantidade("1,5", 0), "1,");
  assert.equal(quantidadeDigitada(limparQuantidade("1,5", 0), 0), 1);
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
