import assert from "node:assert/strict";
import test from "node:test";
import { agendarAtraso, filtroComBusca } from "../src/lib/debounce.ts"; // ".ts" explícito: o Node 24 carrega o TypeScript direto.

// O hook é `useState(valor)` + `useEffect(() => agendarAtraso(valor, ms, setAtual), [valor, ms])`: o cancelamento devolvido
// é o que o React chama a cada mudança de valor e ao desmontar. Aqui simulamos esse ciclo com relógio falso.
function sessao(inicial, ms) {
  let atual = inicial;
  let cancelar = agendarAtraso(inicial, ms, (v) => (atual = v));
  return {
    digita(v) { cancelar(); cancelar = agendarAtraso(v, ms, (x) => (atual = x)); },
    desmonta() { cancelar(); },
    get valor() { return atual; },
  };
}

test("o valor inicial vale sem atraso e só muda depois de ms", (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const s = sessao("", 250);
  assert.equal(s.valor, "");
  s.digita("a");
  t.mock.timers.tick(249);
  assert.equal(s.valor, "");
  t.mock.timers.tick(1);
  assert.equal(s.valor, "a");
});

test("digitar de novo antes do prazo reinicia a espera", (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const s = sessao("", 250);
  s.digita("a");
  t.mock.timers.tick(200);
  s.digita("ab");
  t.mock.timers.tick(200);
  assert.equal(s.valor, "");
  t.mock.timers.tick(50);
  assert.equal(s.valor, "ab");
});

test("voltar ao valor anterior antes do prazo não muda nada", (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const s = sessao("x", 300);
  s.digita("xy");
  t.mock.timers.tick(100);
  s.digita("x");
  t.mock.timers.tick(1000);
  assert.equal(s.valor, "x");
});

test("desmontar cancela a atualização pendente", (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const s = sessao("", 250);
  s.digita("a");
  s.desmonta();
  t.mock.timers.tick(1000);
  assert.equal(s.valor, "");
});

test("filtroComBusca devolve o mesmo objeto quando o texto já é o do filtro", () => {
  const f = { q: "ana", ativo: "1" };
  assert.equal(filtroComBusca(f, "ana"), f);
});

test("filtroComBusca troca só o q e preserva o resto do filtro", () => {
  const f = { q: "", ativo: "1" };
  const novo = filtroComBusca(f, "ana");
  assert.notEqual(novo, f);
  assert.deepEqual(novo, { q: "ana", ativo: "1" });
  assert.equal(f.q, "");
});

test("filtroComBusca limpa o texto quando a busca é apagada", () => {
  assert.deepEqual(filtroComBusca({ q: "ana", ativo: "1" }, ""), { q: "", ativo: "1" });
});
