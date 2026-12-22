// DUP-52: lib/midia com um `matchMedia` falso (liga, desliga, `change`) e sem `matchMedia` nenhum.
import assert from "node:assert/strict";
import test from "node:test";
import { assinarMedia, casa, ponteiroFino, ponteiroGrosso, reduzMovimento, vibrar } from "../src/lib/midia.ts";

/** Instala um matchMedia falso: `estado` diz quais consultas casam; `avisa(q)` dispara o `change` das assinaturas. */
function instalar(estado) {
  const ouvintes = new Map();
  globalThis.matchMedia = (q) => ({
    get matches() { return Boolean(estado[q]); },
    addEventListener: (_t, f) => { (ouvintes.get(q) ?? ouvintes.set(q, new Set()).get(q)).add(f); },
    removeEventListener: (_t, f) => { ouvintes.get(q)?.delete(f); },
  });
  return { avisa: (q) => ouvintes.get(q)?.forEach((f) => f()), total: (q) => ouvintes.get(q)?.size ?? 0 };
}
const limpar = () => { delete globalThis.matchMedia; delete globalThis.navigator; };
const RM = "(prefers-reduced-motion: reduce)";

test("reduzMovimento e ponteiros leem a consulta certa, na hora de cada chamada", () => {
  const estado = { [RM]: true, "(pointer: fine)": true };
  instalar(estado);
  assert.equal(reduzMovimento(), true);
  assert.equal(ponteiroFino(), true);
  assert.equal(ponteiroGrosso(), false);
  estado[RM] = false;
  assert.equal(reduzMovimento(), false);
  limpar();
});

test("sem matchMedia (SSR e teste) nada casa e nada quebra", () => {
  limpar();
  assert.equal(casa("(min-width: 1px)"), false);
  assert.equal(reduzMovimento(), false);
  const cancela = assinarMedia("(min-width: 1px)")(() => {});
  assert.doesNotThrow(cancela);
});

test("assinarMedia avisa no change e para de avisar ao cancelar", () => {
  const f = instalar({});
  let n = 0;
  const cancela = assinarMedia("(max-width: 600px)")(() => n++);
  f.avisa("(max-width: 600px)");
  assert.equal(n, 1);
  f.avisa(RM);
  assert.equal(n, 1);
  cancela();
  f.avisa("(max-width: 600px)");
  assert.equal(n, 1);
  assert.equal(f.total("(max-width: 600px)"), 0);
  limpar();
});

test("vibrar: ok e erro ficam mudos com menos movimento; toque sempre vibra; sem vibrate não quebra", () => {
  const chamadas = [];
  const estado = { [RM]: false };
  instalar(estado);
  Object.defineProperty(globalThis, "navigator", { value: { vibrate: (p) => chamadas.push(p) }, configurable: true });
  vibrar("ok");
  vibrar("erro");
  vibrar("toque");
  assert.deepEqual(chamadas, [40, [60, 50, 60], 8]);
  chamadas.length = 0;
  estado[RM] = true;
  vibrar("ok");
  vibrar("erro");
  vibrar("toque");
  assert.deepEqual(chamadas, [8]);
  Object.defineProperty(globalThis, "navigator", { value: {}, configurable: true });
  assert.doesNotThrow(() => vibrar("ok"));
  limpar();
});
