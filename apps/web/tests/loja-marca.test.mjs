import assert from "node:assert/strict";
import test from "node:test";
import { CORES, coresDasLojas, inicialDaLoja, lojaCombina, nomesRepetidos } from "../src/shell/loja-marca-regras.ts";

// SELETOR-63: a marca desenhada de quem não tem logomarca, o nome repetido e o filtro das lojas.

const ids = (n) => Array.from({ length: n }, (_, i) => `0198c0de-${String(i).padStart(4, "0")}-7000-8000-000000000000`);

test("a letra é a primeira letra ou número do nome, maiúscula", () => {
  assert.equal(inicialDaLoja("  ágata modas"), "Á");
  assert.equal(inicialDaLoja("«Loja» 2"), "L");
  assert.equal(inicialDaLoja("123 Center"), "1");
  assert.equal(inicialDaLoja("🛒 mercado"), "M");
  assert.equal(inicialDaLoja("🛒"), "🛒");
  assert.equal(inicialDaLoja("   "), "?");
});

test("até oito lojas, nenhuma cor repete; a ordem em que chegam não muda nada", () => {
  const lojas = ids(CORES);
  const cores = coresDasLojas(lojas);
  assert.equal(new Set(cores.values()).size, CORES);
  for (const c of cores.values()) assert.ok(c >= 0 && c < CORES);
  assert.deepEqual([...coresDasLojas([...lojas].reverse())].sort(), [...cores].sort());
});

test("loja nova não troca a cor das antigas; com mais de oito, todas continuam com cor", () => {
  const antes = coresDasLojas(ids(5));
  const depois = coresDasLojas(ids(12));
  for (const [id, cor] of antes) assert.equal(depois.get(id), cor);
  assert.equal(depois.size, 12);
  for (const c of depois.values()) assert.ok(c >= 0 && c < CORES);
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
