import assert from "node:assert/strict";
import test from "node:test";
import { observarAteChegar } from "../src/lib/quando-perto.ts"; // ".ts" explícito: o Node 24 carrega o TypeScript direto.

function fabrica() {
  const criados = [];
  const criar = (cb) => {
    const io = { cb, observados: [], desconexoes: 0, observe(n) { this.observados.push(n); }, disconnect() { this.desconexoes++; } };
    criados.push(io);
    return io;
  };
  return { criados, criar };
}

test("observa o elemento e só avisa quando ele cruza a faixa", () => {
  const f = fabrica();
  let chegou = 0;
  const el = {};
  observarAteChegar(el, f.criar, () => chegou++);
  assert.deepEqual(f.criados[0].observados, [el]);
  f.criados[0].cb([{ isIntersecting: false }]);
  assert.equal(chegou, 0);
  f.criados[0].cb([{ isIntersecting: true }]);
  assert.equal(chegou, 1);
});

test("avisa uma vez só e desconecta depois da primeira (como hoje)", () => {
  const f = fabrica();
  let chegou = 0;
  observarAteChegar({}, f.criar, () => chegou++);
  f.criados[0].cb([{ isIntersecting: true }]);
  f.criados[0].cb([{ isIntersecting: true }]);
  assert.equal(chegou, 1);
  assert.equal(f.criados[0].desconexoes, 1);
});

test("qualquer entrada que cruza basta (lote com várias entradas)", () => {
  const f = fabrica();
  let chegou = 0;
  observarAteChegar({}, f.criar, () => chegou++);
  f.criados[0].cb([{ isIntersecting: false }, { isIntersecting: true }]);
  assert.equal(chegou, 1);
});

test("o cancelamento desconecta sem avisar", () => {
  const f = fabrica();
  let chegou = 0;
  const parar = observarAteChegar({}, f.criar, () => chegou++);
  parar();
  assert.equal(f.criados[0].desconexoes, 1);
  assert.equal(chegou, 0);
});
