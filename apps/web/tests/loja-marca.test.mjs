import assert from "node:assert/strict";
import test from "node:test";
import { CORES, corDaLoja, inicialDaLoja, lojaCombina, nomesRepetidos } from "../src/shell/loja-marca-regras.ts";

// SELETOR-63: a marca desenhada de quem não tem logomarca, o nome repetido e o filtro das lojas.

test("a letra é a primeira letra ou número do nome, maiúscula", () => {
  assert.equal(inicialDaLoja("  ágata modas"), "Á");
  assert.equal(inicialDaLoja("«Loja» 2"), "L");
  assert.equal(inicialDaLoja("123 Center"), "1");
  assert.equal(inicialDaLoja("🛒 mercado"), "M");
  assert.equal(inicialDaLoja("🛒"), "🛒");
  assert.equal(inicialDaLoja("   "), "?");
});

test("a cor sai da ordem de criação: até oito nenhuma repete, e a nona volta à primeira", () => {
  const cores = Array.from({ length: CORES }, (_, i) => corDaLoja({ ordem: i + 1 }));
  assert.deepEqual(cores, [...Array(CORES).keys()]);
  assert.equal(corDaLoja({ ordem: CORES + 1 }), corDaLoja({ ordem: 1 }));
});

test("a cor é da loja, não de quem olha: quem vê só a quinta a vê igual; sem ordem (lista antiga) vale a primeira", () => {
  const todas = [1, 2, 3, 4, 5].map((ordem) => ({ ordem }));
  const soAQuinta = [todas[4]];
  assert.equal(corDaLoja(soAQuinta[0]), 4);
  assert.equal(corDaLoja({}), 0);
  assert.equal(corDaLoja(undefined), 0);
});

test("nome repetido ignora acento, caixa e espaço sobrando", () => {
  const r = nomesRepetidos([
    { id: "a", nome: "Praça  Central" },
    { id: "b", nome: "praca central " },
    { id: "c", nome: "Praça Norte" },
  ]);
  assert.deepEqual([...r].sort(), ["a", "b"]);
});

test("o filtro acha pelo nome sem acento e pelos números do CNPJ", () => {
  const loja = { nome: "Praça Central", cnpj: "11222333000181" };
  assert.ok(lojaCombina(loja, ""));
  assert.ok(lojaCombina(loja, "PRACA"));
  assert.ok(lojaCombina(loja, "11.222.333/0001"));
  assert.ok(!lojaCombina(loja, "norte"));
  assert.ok(!lojaCombina({ nome: "Praça Central" }, "99"));
});
