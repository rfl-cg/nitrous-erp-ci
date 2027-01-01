// Rode: node --test scripts/check-gatilho-mais.test.mjs
import assert from "node:assert/strict";
import test from "node:test";
import { achar } from "./check-gatilho-mais.mjs";

test("achar: pega o botão escrito à mão, em uma linha e em várias", () => {
  assert.deepEqual(achar('trigger={({ toggle, ref, open }) => <button ref={ref} className="btn" onClick={toggle} aria-expanded={open} data-testid="lote-acoes"><DotsThree className="ic" />Ações</button>}'), [1]);
  assert.deepEqual(
    achar('x\n<button ref={ref} className="btn ghost" onClick={toggle} aria-expanded={open}>\n  <DotsThree className="ic" />\n  Mais\n</button>'),
    [2],
  );
  assert.deepEqual(achar('<button ref={ref} className="btn ghost" onClick={toggle} aria-label="Mais ações">\n<DotsThree className="ic" />'), [1]);
});
test("achar: ignora comentário, icon-btn, texto antes do ícone, vertical e o uso do gatilho", () => {
  assert.deepEqual(achar('// <button ref={ref} className="btn" onClick={toggle}><DotsThree />'), []);
  assert.deepEqual(achar('<button ref={ref} className="icon-btn" onClick={toggle} aria-label="x"><DotsThree className="ic" weight="bold" /></button>'), []);
  assert.deepEqual(achar('<button ref={ref} className="btn ghost" onClick={toggle}>Editar <DotsThree className="ic" /></button>'), []);
  assert.deepEqual(achar('<button ref={ref} className="btn ghost" onClick={toggle}><DotsThreeVertical className="ic" /></button>'), []);
  assert.deepEqual(achar("<Popover trigger={gatilhoMais({ contagem: sel.length })}>"), []);
});
