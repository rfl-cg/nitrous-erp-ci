import assert from "node:assert/strict";
import test from "node:test";
import { iniciarRelogio, noPrazo } from "../src/lib/agora.ts"; // ".ts" explícito: o Node 24 carrega o TypeScript direto.

test("aplica Date.now() a cada intervalo, sem tique antes do prazo", (t) => {
  t.mock.timers.enable({ apis: ["setInterval", "Date"], now: 1000 });
  const vistos = [];
  iniciarRelogio(1000, (n) => vistos.push(n));
  t.mock.timers.tick(999);
  assert.deepEqual(vistos, []);
  t.mock.timers.tick(1);
  assert.deepEqual(vistos, [2000]);
  t.mock.timers.tick(1000);
  t.mock.timers.tick(1000);
  assert.deepEqual(vistos, [2000, 3000, 4000]);
});

test("a parada limpa o intervalo (não sobra tique depois de desmontar)", (t) => {
  t.mock.timers.enable({ apis: ["setInterval", "Date"], now: 0 });
  let n = 0;
  const parar = iniciarRelogio(60000, () => n++);
  t.mock.timers.tick(60000);
  assert.equal(n, 1);
  parar();
  t.mock.timers.tick(180000);
  assert.equal(n, 1);
});

test("cada chamada tem o seu intervalo (um por montagem)", (t) => {
  t.mock.timers.enable({ apis: ["setInterval", "Date"], now: 0 });
  let a = 0, b = 0;
  const pararA = iniciarRelogio(1000, () => a++);
  iniciarRelogio(1000, () => b++);
  pararA();
  t.mock.timers.tick(3000);
  assert.deepEqual([a, b], [0, 3]);
});

test("noPrazo: temporizador que dispara antes do prazo se rearma sozinho", (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  let agora = 0;
  t.mock.method(Date, "now", () => agora);
  let vezes = 0;
  noPrazo(1000, () => vezes++);
  agora = 999; // o temporizador dispara 1 ms adiantado
  t.mock.timers.tick(1000);
  assert.equal(vezes, 0);
  agora = 1000;
  t.mock.timers.tick(1);
  assert.equal(vezes, 1);
});

test("noPrazo: conferir de novo não soma temporizadores", (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  let agora = 0;
  t.mock.method(Date, "now", () => agora);
  let vezes = 0;
  const conferir = noPrazo(1000, () => vezes++);
  conferir();
  conferir();
  agora = 1000;
  t.mock.timers.tick(1000);
  assert.equal(vezes, 1);
});
