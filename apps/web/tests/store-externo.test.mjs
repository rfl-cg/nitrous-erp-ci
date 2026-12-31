import assert from "node:assert/strict";
import test from "node:test";
import { criarArmazem, criarAvisos } from "../src/lib/store-externo.ts";

test("criarAvisos: avisa quem assinou e para de avisar quem cancelou, sem vazar ouvinte", () => {
  const a = criarAvisos();
  let x = 0, y = 0;
  const cancelaX = a.assinar(() => x++);
  a.assinar(() => y++);
  assert.equal(a.tamanho(), 2);
  a.avisar();
  cancelaX();
  cancelaX(); // cancelar duas vezes não quebra
  a.avisar();
  assert.deepEqual([x, y], [1, 2]);
  assert.equal(a.tamanho(), 1);
});

test("criarArmazem: valor inicial, snapshot estável e aviso só quando muda", () => {
  const obj = { n: 1 };
  const s = criarArmazem(obj);
  assert.equal(s.obter(), obj);
  assert.equal(s.obter(), s.obter(), "mesma referência entre leituras");
  let avisos = 0;
  const cancela = s.assinar(() => avisos++);
  s.definir(obj); // mesma referência: nada
  assert.equal(avisos, 0);
  s.definir({ n: 2 });
  assert.equal(avisos, 1);
  assert.equal(s.obter().n, 2);
  s.definir((a) => ({ n: a.n + 1 }));
  assert.equal(s.obter().n, 3);
  cancela();
  s.definir({ n: 9 });
  assert.equal(avisos, 2, "cancelado não é mais avisado");
});

test("criarArmazem: primitivo igual não avisa; `igual` customizado decide o que é mudança", () => {
  const p = criarArmazem("desktop");
  let n = 0;
  p.assinar(() => n++);
  p.definir("desktop");
  p.definir("celular");
  assert.equal(n, 1);

  const raso = (a, b) => a.x === b.x && a.y === b.y;
  const o = criarArmazem({ x: 1, y: 2 }, { igual: raso });
  const antes = o.obter();
  let m = 0;
  o.assinar(() => m++);
  o.mesclar({ x: 1 });
  assert.equal(m, 0);
  assert.equal(o.obter(), antes, "igual mantém o snapshot anterior");
  o.mesclar({ y: 3 });
  assert.equal(m, 1);
  assert.deepEqual(o.obter(), { x: 1, y: 3 });
});

test("criarArmazem: sem `igual`, mesclar sempre avisa (objeto novo); silencioso troca sem avisar", () => {
  const s = criarArmazem({ a: 1 });
  let n = 0;
  s.assinar(() => n++);
  s.mesclar({ a: 1 });
  assert.equal(n, 1);
  s.definir({ a: 5 }, { silencioso: true });
  assert.equal(n, 1);
  assert.equal(s.obter().a, 5);
});

test("criarArmazem: ouvinte que se cancela durante o aviso não derruba os outros", () => {
  const s = criarArmazem(0);
  const ordem = [];
  const c1 = s.assinar(() => { ordem.push(1); c1(); });
  s.assinar(() => ordem.push(2));
  s.definir(1);
  s.definir(2);
  assert.deepEqual(ordem, [1, 2, 2]);
});
