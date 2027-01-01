// Rode: node --test scripts/check-radios-teclado.test.mjs
import assert from "node:assert/strict";
import test from "node:test";
import { achar } from "./check-radios-teclado.mjs";

const botao = '<button role="radio" aria-checked={v === 1} onClick={() => set(1)}>A</button>';

test("achar: reprova o grupo de botões sem o teclado, com a linha", () => {
  assert.deepEqual(achar(`<div role="radiogroup" aria-label="X">${botao}</div>`), [1]);
  assert.deepEqual(achar(`x\n<div\n  className={a > 1 ? "on" : ""}\n  role="radiogroup">\n  ${botao}\n</div>`), [4]);
  assert.deepEqual(achar('<span role={"radiogroup"}><Opcoes /></span>'), [1]); // opções em outro componente
});

test("achar: aceita com o teclado, os de input e o comentado", () => {
  assert.deepEqual(achar(`<div role="radiogroup" {...radiosTeclado()}>${botao}</div>`), []);
  assert.deepEqual(achar(`<div {...radiosTeclado(true)} onClick={() => x} role="radiogroup">${botao}</div>`), []);
  assert.deepEqual(achar('<div role="radiogroup">{l.map((o) => <label key={o}><input type="radio" name="r" onChange={() => set(o)} /></label>)}</div>'), []);
  assert.deepEqual(achar(`// <div role="radiogroup">${botao}</div>`), []);
  assert.deepEqual(achar('const SELETOR = \'td, [role="radiogroup"]\';'), []);
  assert.deepEqual(achar(`<button onClick={(e) => e.currentTarget.closest('[role="radiogroup"]')} data-role="radiogroup">A</button>`), []);
});

test("achar: olha só o conteúdo do próprio grupo, mesmo com tags iguais dentro", () => {
  // o input de fora não salva o grupo; o de dentro de um <div> aninhado vale
  assert.deepEqual(achar(`<div role="radiogroup"><div />${botao}</div><input type="radio" />`), [1]);
  assert.deepEqual(achar('<div role="radiogroup"><div className="a"><input type="radio" /></div></div>'), []);
  assert.deepEqual(achar(`<div role="radiogroup"><div>a</div></div>\n<div role="radiogroup" {...radiosTeclado()}>${botao}</div>`), [1]);
});
