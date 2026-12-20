// DUP-57: criarRealce (o miolo de useRealce) com relógio falso.
import assert from "node:assert/strict";
import test from "node:test";
import { criarRealce } from "../src/lib/realce.ts";

const sessao = (vazio, ms) => {
  const r = { v: vazio };
  return { r, c: criarRealce((x) => (r.v = x), vazio, ms) };
};

test("liga na hora e volta a vazio no prazo", (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const { r, c } = sessao("", 480);
  c.ligar("a");
  assert.equal(r.v, "a");
  t.mock.timers.tick(479);
  assert.equal(r.v, "a");
  t.mock.timers.tick(1);
  assert.equal(r.v, "");
});

test("segundo realce não é apagado pelo timer do primeiro", (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const { r, c } = sessao("", 480);
  c.ligar("a");
  t.mock.timers.tick(300);
  c.ligar("b");
  t.mock.timers.tick(300); // o timer do primeiro venceria aqui
  assert.equal(r.v, "b");
  t.mock.timers.tick(180);
  assert.equal(r.v, "");
});

test("cancelar (desmontar) tira o timer pendente: nada é aplicado depois", (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const { r, c } = sessao("", 1000);
  c.ligar("a");
  c.cancelar();
  t.mock.timers.tick(2000);
  assert.equal(r.v, "a");
});
