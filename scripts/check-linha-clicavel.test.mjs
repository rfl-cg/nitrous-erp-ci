// Rode: node --test scripts/check-linha-clicavel.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { analisar } from "./check-linha-clicavel.mjs";

test("linha com linhaClicavel passa, em uma ou várias linhas", () => {
  assert.deepEqual(analisar('<tr key={1} {...linhaClicavel(() => abrir(1))} className="x">'), []);
  assert.deepEqual(analisar("<tr\n  key={1}\n  {...linhaClicavel(() => abrir(1))}\n  onDoubleClick={() => z()}\n>"), []);
});
test("tr sem onClick passa", () => assert.deepEqual(analisar("<tr key={1}><td onClick={() => a()}>x</td></tr>"), []));
test("tr com onClick sem linhaClicavel reprova, com a linha certa", () => {
  assert.deepEqual(analisar("a\n<tr onClick={() => abrir(1)}>"), [2]);
  assert.deepEqual(analisar("x\ny\n<tr\n  key={1}\n  onClick={(e) => { if (e.target) return; abrir(); }}\n>"), [3]);
});
test("seta => dentro do onClick não fecha a tag antes da hora", () => {
  assert.deepEqual(analisar("<tr className={a ? 'b' : ''} onClick={() => abrir(1)}>"), [1]);
});
test("motion.tr com onClick reprova", () => assert.deepEqual(analisar("<motion.tr onClick={() => a()}>"), [1]));
test("A11Y-04: li e div com onClick sem teclado reprovam, com a linha certa", () => {
  assert.deepEqual(analisar("a\n<li key={1} onClick={() => nav(1)}>"), [2]);
  assert.deepEqual(analisar('x\n<div className="hr" onClick={(e) => { if (e.target) a(); }} />'), [2]);
  assert.deepEqual(analisar("<motion.div\n  onClick={() => a()}\n>"), [1]);
});
test("A11Y-04: li e div com teclado, role, stopPropagation ou exceção justificada passam", () => {
  assert.deepEqual(analisar("<li {...linhaClicavel(() => a(), { href: '/x' })}>"), []);
  assert.deepEqual(analisar('<div tabIndex={0} onClick={() => a()} onKeyDown={b}>'), []);
  assert.deepEqual(analisar('<div role="button" onClick={() => a()}>'), []);
  assert.deepEqual(analisar("<div className=\"fundo\" onClick={(e) => e.stopPropagation()}>"), []);
  assert.deepEqual(analisar('<div data-sem-teclado="o teclado usa o botão Novo" onClick={() => a()}>'), []);
});
test("A11Y-04: div sem onClick e botão com onClick passam", () => {
  assert.deepEqual(analisar("<div className=\"x\"><button onClick={() => a()}>ok</button></div>"), []);
});
