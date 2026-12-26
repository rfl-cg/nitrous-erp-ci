// Rode: node --test scripts/check-colunas-menu.test.mjs
import assert from "node:assert/strict";
import test from "node:test";
import { achar } from "./check-colunas-menu.mjs";

test("achar: pega o botão «Colunas» escrito à mão, nas duas formas de rótulo", () => {
  assert.deepEqual(achar('<button className="btn ghost" aria-label="Colunas">'), [1]);
  assert.deepEqual(achar('x\n<button className="icon-btn" aria-label="Gerenciar colunas">'), [2]);
  assert.deepEqual(achar("<button aria-label={'Colunas'}>"), [1]);
});
test("achar: ignora comentário, o ícone do Quadro e outros rótulos", () => {
  assert.deepEqual(achar('// <button aria-label="Colunas">'), []);
  assert.deepEqual(achar('<button className="btn ghost"><Columns className="ic" /> Quadro</button>'), []);
  assert.deepEqual(achar('<button aria-label="Colunas do quadro">'), []);
  assert.deepEqual(achar('<ColunasMenu rotulo="Gerenciar colunas" />'), []);
});
