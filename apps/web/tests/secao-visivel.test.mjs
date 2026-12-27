import assert from "node:assert/strict";
import test from "node:test";
import { seguirSecoes } from "../src/lib/secao-visivel.ts"; // ".ts" explícito: o Node 24 carrega o TypeScript direto.

// IntersectionObserver e MutationObserver falsos: contam quantos foram criados e o que cada um observa.
function mundo(idsIniciais) {
  const criados = [];
  let nos = idsIniciais.map((id) => ({ id }));
  let avisar = null;
  let vigias = 0;
  const visiveis = [];
  const parar = seguirSecoes({
    nos: () => nos,
    criar: (cb) => {
      const io = { cb, observados: new Set(), desligado: false, observe(n) { this.observados.add(n); }, unobserve(n) { this.observados.delete(n); }, disconnect() { this.desligado = true; this.observados.clear(); } };
      criados.push(io);
      return io;
    },
    vigiar: (sync) => { avisar = sync; vigias++; return () => { avisar = null; vigias--; }; },
    aoVisivel: (id) => visiveis.push(id),
  });
  return { criados, visiveis, parar, get vigias() { return vigias; }, troca(ids) { nos = ids.map((id) => ({ id })); avisar?.(); }, adiciona(...ids) { nos = [...nos, ...ids.map((id) => ({ id }))]; avisar?.(); }, remove(id) { nos = nos.filter((n) => n.id !== id); avisar?.(); }, get nos() { return nos; }, avisar() { avisar?.(); } };
}

test("cria UM observador por montagem e observa todas as seções", () => {
  const m = mundo(["s-dados", "s-precos"]);
  assert.equal(m.criados.length, 1);
  assert.equal(m.criados[0].observados.size, 2);
});

test("sincronizar sem mudança nos nós não observa nem solta nada (o oposto do efeito sem dependências de antes)", () => {
  const m = mundo(["a", "b"]);
  const io = m.criados[0];
  const chamadas = [];
  const { observe, unobserve } = io;
  io.observe = (n) => { chamadas.push("observe"); observe.call(io, n); };
  io.unobserve = (n) => { chamadas.push("unobserve"); unobserve.call(io, n); };
  m.avisar(); // a página mudou, mas os nós `.fsec` são os mesmos
  m.avisar();
  assert.deepEqual(chamadas, []);
  assert.equal(m.criados.length, 1);
  assert.equal(io.desligado, false);
  assert.equal(io.observados.size, 2);
});

test("seção que aparece depois passa a ser observada; a que some é solta", () => {
  const m = mundo(["a"]);
  const io = m.criados[0];
  m.adiciona("b");
  assert.equal(io.observados.size, 2);
  const a = m.nos[0];
  m.remove("a");
  assert.equal(io.observados.has(a), false);
  assert.equal(io.observados.size, 1);
  assert.equal(m.criados.length, 1);
});

test("só a entrada que cruza a faixa avisa o id", () => {
  const m = mundo(["a", "b"]);
  m.criados[0].cb([{ isIntersecting: false, target: { id: "a" } }, { isIntersecting: true, target: { id: "b" } }]);
  assert.deepEqual(m.visiveis, ["b"]);
});

test("ao desmontar desliga o observador e a vigia", () => {
  const m = mundo(["a"]);
  m.parar();
  assert.equal(m.criados[0].desligado, true);
  assert.equal(m.vigias, 0);
});
