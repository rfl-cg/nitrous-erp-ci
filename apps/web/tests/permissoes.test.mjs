import assert from "node:assert/strict";
import test from "node:test";
import { bloquear, cobre, inclui, liberar, podeComPermissoes } from "../src/lib/permissoes.ts";

test("cobre: igual, curinga total e de módulo", () => {
  assert.equal(cobre("vendas.ver", "vendas.ver"), true);
  assert.equal(cobre("vendas.ver", "vendas.criar"), false);
  assert.equal(cobre("*", "qualquer.coisa"), true);
  assert.equal(cobre("vendas.*", "vendas.pedidos.criar"), true);
  assert.equal(cobre("vendas.*", "vendasx.ver"), false);
  assert.equal(cobre("vendas.*", "vendas"), false);
  assert.equal(cobre("*.ver", "vendas.ver"), false, "curinga no início não vale");
  assert.equal(cobre("vendas.*.ver", "vendas.pedidos.ver"), false, "curinga no meio não vale");
});

test("inclui", () => {
  assert.equal(inclui([], "a.b"), false);
  assert.equal(inclui(["x.y", "a.*"], "a.b"), true);
  assert.equal(inclui(["x.y"], "a.b"), false);
});

test("liberar não repete o que o curinga já cobre", () => {
  assert.deepEqual(liberar(["a.*"], ["a.b", "c.d", "c.d"]), ["a.*", "c.d"]);
});

test("bloquear troca só o curinga que cobre a chave", () => {
  const catalogo = ["a.b", "a.c", "d.e"];
  assert.deepEqual(bloquear(["a.*", "d.e"], ["a.b"], catalogo), { permissoes: ["a.c", "d.e"], perdeTodasLojas: false });
  assert.deepEqual(bloquear(["*"], ["a.b"], catalogo), { permissoes: ["a.c", "d.e"], perdeTodasLojas: true });
  assert.deepEqual(bloquear(["a.b", "x.*"], ["a.b"], catalogo), { permissoes: ["x.*"], perdeTodasLojas: false });
});

test("podeComPermissoes: alternativas, lista vazia e undefined", () => {
  assert.equal(podeComPermissoes(["a.b"], "a.b"), true);
  assert.equal(podeComPermissoes(["a.c"], "a.b|a.c"), true);
  assert.equal(podeComPermissoes(["a.d"], "a.b|a.c"), false);
  assert.equal(podeComPermissoes(["a.*"], "x.y|a.z"), true);
  assert.equal(podeComPermissoes(["*"], "qualquer"), true);
  assert.equal(podeComPermissoes([], "a.b"), false);
  assert.equal(podeComPermissoes(undefined, "a.b"), false);
});
