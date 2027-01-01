import assert from "node:assert/strict";
import test from "node:test";
import { comTrava } from "../src/lib/trava.ts";

// Sem Web Locks (contexto sem HTTPS, navegador antigo): o Node tem a API, então o teste a esconde.
Object.defineProperty(globalThis.navigator, "locks", { value: undefined, configurable: true });
const volta = () => new Promise((ok) => setImmediate(ok));

test("sem Web Locks, a fila na aba roda uma ação por vez por nome e o erro de uma não para a seguinte", async () => {
  const passos = [];
  const acao = (n, falha) => async () => {
    passos.push(`começa ${n}`);
    await volta();
    passos.push(`termina ${n}`);
    if (falha) throw new Error(n);
    return n;
  };
  const a = comTrava("x", acao("a", true), true);
  const b = comTrava("x", acao("b"), true);
  await assert.rejects(a, /a/);
  assert.equal(await b, "b");
  assert.deepEqual(passos, ["começa a", "termina a", "começa b", "termina b"]);
});

test("sem Web Locks e sem fila na aba, a ação roda direto", async () => {
  const passos = [];
  const acao = (n) => async () => {
    passos.push(`começa ${n}`);
    await volta();
  };
  await Promise.all([comTrava("y", acao("a")), comTrava("y", acao("b"))]);
  assert.deepEqual(passos, ["começa a", "começa b"]);
});
