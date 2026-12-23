import assert from "node:assert/strict";
import test from "node:test";
import { ehListaTexto, gravarPref, lerPref } from "../src/lib/prefs-local.ts";
import { gravarPrefs, lerPrefs } from "../src/lib/prefs-aparelho.ts";

// localStorage falso: guarda texto; `lanca` faz getItem/setItem lançarem (armazenamento bloqueado).
function fake({ lanca = false } = {}) {
  const m = new Map();
  globalThis.localStorage = {
    getItem(k) { if (lanca) throw new Error("bloqueado"); return m.has(k) ? m.get(k) : null; },
    setItem(k, v) { if (lanca) throw new Error("bloqueado"); m.set(k, String(v)); },
  };
  return m;
}
const ehLista = (v) => Array.isArray(v);
const PADRAO = ["a", "b"];

test("ausente devolve o padrão", () => {
  fake();
  assert.deepEqual(lerPref("k", PADRAO, ehLista), PADRAO);
});
test("grava e lê no mesmo formato de sempre (JSON.stringify do valor)", () => {
  const m = fake();
  gravarPref("k", ["x"]);
  assert.equal(m.get("k"), '["x"]');
  assert.deepEqual(lerPref("k", PADRAO, ehLista), ["x"]);
  m.set("antiga", '["numero","nfe"]'); // o que as telas já guardavam
  assert.deepEqual(lerPref("antiga", PADRAO, ehLista), ["numero", "nfe"]);
});
test("JSON inválido e «null» voltam ao padrão", () => {
  const m = fake();
  m.set("k", "{quebrado");
  assert.deepEqual(lerPref("k", PADRAO, ehLista), PADRAO);
  m.set("k", "null");
  assert.deepEqual(lerPref("k", PADRAO, ehLista), PADRAO);
});
test("valor de outro formato é recusado pela validação", () => {
  const m = fake();
  m.set("k", '{"a":1}');
  assert.deepEqual(lerPref("k", PADRAO, ehLista), PADRAO);
  assert.deepEqual(lerPref("k", PADRAO), { a: 1 }); // sem validação, vale o que veio
});
test("armazenamento que lança: ler devolve o padrão e gravar não lança", () => {
  fake({ lanca: true });
  assert.deepEqual(lerPref("k", PADRAO, ehLista), PADRAO);
  assert.doesNotThrow(() => gravarPref("k", ["x"]));
});
test("sem localStorage nenhum (ReferenceError) também não lança", () => {
  delete globalThis.localStorage;
  assert.deepEqual(lerPref("k", PADRAO), PADRAO);
  assert.doesNotThrow(() => gravarPref("k", 1));
});

// ROB-17: preferências do aparelho (tema e densidade, chave `nitrous:prefs`) e validador de lista de textos.
test("prefs-aparelho: ausente, formato antigo e gravação no mesmo JSON de sempre", () => {
  const m = fake();
  assert.deepEqual(lerPrefs(), {});
  m.set("nitrous:prefs", '{"theme":"dark","density":"compact"}'); // o que já estava guardado
  assert.deepEqual(lerPrefs(), { theme: "dark", density: "compact" });
  gravarPrefs({ ...lerPrefs(), theme: "light" });
  assert.equal(m.get("nitrous:prefs"), '{"theme":"light","density":"compact"}');
  assert.deepEqual(lerPrefs(), { theme: "light", density: "compact" });
});
test("prefs-aparelho: valor de outro formato ou JSON quebrado vira {}", () => {
  const m = fake();
  for (const ruim of ['["dark"]', "null", '"dark"', "42", "{quebrado"]) {
    m.set("nitrous:prefs", ruim);
    assert.deepEqual(lerPrefs(), {}, ruim);
  }
});
test("prefs-aparelho: armazenamento que lança não derruba leitura nem gravação", () => {
  fake({ lanca: true });
  assert.deepEqual(lerPrefs(), {});
  assert.doesNotThrow(() => gravarPrefs({ theme: "dark" }));
});
test("ehListaTexto aceita só lista de textos", () => {
  assert.equal(ehListaTexto(["a", "b"]), true);
  assert.equal(ehListaTexto([]), true);
  for (const v of [[1], ["a", null], { a: 1 }, "a", null, undefined]) assert.equal(ehListaTexto(v), false);
  const m = fake();
  m.set("k", '["a",3]');
  assert.deepEqual(lerPref("k", PADRAO, ehListaTexto), PADRAO);
});
