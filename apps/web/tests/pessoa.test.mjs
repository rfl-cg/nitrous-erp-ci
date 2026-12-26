import assert from "node:assert/strict";
import test from "node:test";
import { dadosDaParte, enderecoPrincipal, telefoneDe, telefoneExibido } from "../src/lib/pessoa.ts";

const a = { id: "a", principal: false, cidade: "Recife" };
const b = { id: "b", principal: true, cidade: "Olinda" };
const c = { id: "c", cidade: "Paulista" };

test("enderecoPrincipal: sem endereço devolve undefined", () => {
  assert.equal(enderecoPrincipal(undefined), undefined);
  assert.equal(enderecoPrincipal(null), undefined);
  assert.equal(enderecoPrincipal([]), undefined);
});

test("enderecoPrincipal: um só endereço, marcado ou não", () => {
  assert.equal(enderecoPrincipal([a]), a);
  assert.equal(enderecoPrincipal([b]), b);
});

test("enderecoPrincipal: o marcado principal ganha mesmo sendo o segundo", () => {
  assert.equal(enderecoPrincipal([a, b]), b);
  assert.equal(enderecoPrincipal([a, c, b]), b);
});

test("enderecoPrincipal: nenhum principal fica com o primeiro", () => {
  assert.equal(enderecoPrincipal([a, c]), a);
  assert.equal(enderecoPrincipal([c, a]), c);
});

test("enderecoPrincipal: com dois marcados, fica o primeiro marcado (a ordem recebida)", () => {
  const b2 = { id: "b2", principal: true };
  assert.equal(enderecoPrincipal([a, b, b2]), b);
});

test("telefoneDe: celular, senão telefone, senão vazio", () => {
  assert.equal(telefoneDe({ celular: "81999990000", telefone: "8133330000" }), "81999990000");
  assert.equal(telefoneDe({ celular: "", telefone: "8133330000" }), "8133330000");
  assert.equal(telefoneDe({ celular: null, telefone: "8133330000" }), "8133330000");
  assert.equal(telefoneDe({ celular: "81999990000", telefone: "" }), "81999990000");
  assert.equal(telefoneDe({ celular: "", telefone: "" }), "");
  assert.equal(telefoneDe({}), "");
});

test("dadosDaParte: os 12 campos da pessoa e do endereço, com a razão social no nome", () => {
  const p = { documento: "11222333000181", nome: "Mercado Teste", razao_social: "Mercado Teste LTDA", im: "123", email: "x@nitrous.test", celular: "", telefone: "8133330000" };
  const e = { cep: "50000000", logradouro: "Rua A", numero: "10", complemento: "Sala 2", bairro: "Centro", cidade: "Recife", uf: "PE" };
  assert.deepEqual(dadosDaParte(p, e), {
    documento: "11222333000181",
    nome: "Mercado Teste LTDA",
    im: "123",
    email: "x@nitrous.test",
    telefone: "8133330000",
    cep: "50000000",
    logradouro: "Rua A",
    numero: "10",
    complemento: "Sala 2",
    bairro: "Centro",
    cidade: "Recife",
    uf: "PE",
  });
});

test("dadosDaParte: sem endereço nem opcionais, tudo vira texto vazio e o nome vem do nome", () => {
  const r = dadosDaParte({ nome: "Maria" });
  assert.equal(r.nome, "Maria");
  assert.deepEqual(Object.values({ ...r, nome: "" }).filter((v) => v !== ""), []);
  assert.equal(Object.keys(r).length, 12);
});

test("telefoneExibido: o fixo primeiro, senão o celular (a ordem contrária à do telefoneDe)", () => {
  assert.equal(telefoneExibido({ telefone: "8133334444" }), "8133334444");
  assert.equal(telefoneExibido({ celular: "81999998888" }), "81999998888");
  assert.equal(telefoneExibido({ telefone: "8133334444", celular: "81999998888" }), "8133334444");
  assert.equal(telefoneDe({ telefone: "8133334444", celular: "81999998888" }), "81999998888");
});

test("telefoneExibido: nenhum, nulos ou vazios dão texto vazio; espaços contam como valor (como o || de antes)", () => {
  assert.equal(telefoneExibido({}), "");
  assert.equal(telefoneExibido({ telefone: null, celular: null }), "");
  assert.equal(telefoneExibido({ telefone: "", celular: "" }), "");
  assert.equal(telefoneExibido({ telefone: "", celular: "81999998888" }), "81999998888");
  assert.equal(telefoneExibido({ telefone: " ", celular: "81999998888" }), " ");
});
