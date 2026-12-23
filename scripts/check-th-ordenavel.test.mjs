// Testa o scripts/check-th-ordenavel.mjs com código sintético bom e ruim. Rode: node --test scripts/check-th-ordenavel.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { analisar } from "./check-th-ordenavel.mjs";

test("código bom passa: th comum, ThOrdenavel e botão dentro do th", () => {
  assert.deepEqual(analisar(`<tr><th>Nome</th><th className="r">Valor</th></tr>`), []);
  assert.deepEqual(analisar(`<ThOrdenavel ordem={null} onOrdenar={() => ordenar("nome")}>Nome</ThOrdenavel>`), []);
  assert.deepEqual(analisar(`<th scope="col" aria-sort="none"><button type="button" onClick={() => ordenar(c)}>Nome</button></th>`), []);
  assert.deepEqual(analisar(`<th><input type="checkbox" onChange={() => marcar()} /></th>`), []);
  assert.deepEqual(analisar(`<thead onClick={f}><tr></tr></thead>`), []);
});

test("<th onClick> reprova, com a linha certa", () => {
  const a = analisar("const x = 1;\n<tr><th className=\"sortable\" onClick={() => ordenar(\"nome\")}>Nome</th></tr>");
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
  assert.equal(analisar(`<th onClick={f} aria-sort="ascending">Nome</th>`).length, 1);
  assert.equal(analisar(`<th key={c.id} className="r" title="dica" onClick={() => ordenar(c.sort)}>{c.label}</th>`).length, 1);
  assert.equal(analisar(`<th\n  className="ord"\n  onClick={() => ordenar(c)}\n>Nome</th>`).length, 1);
  assert.equal(analisar(`<th onClick={f} />`).length, 1);
});

test("`>` antes do onClick não esconde o `<th>` (A11Y-17)", () => {
  assert.equal(analisar(`<th style={{ a: b > c }} onClick={f}>Nome</th>`).length, 1);
  assert.equal(analisar(`<th title="a > b" onClick={f}>Nome</th>`).length, 1);
  assert.equal(analisar(`<th className={n > 2 ? "r" : ""} onClick={() => f(a > b)}>Nome</th>`).length, 1);
});

test("vários na mesma linha contam um por um", () => {
  assert.equal(analisar(`<tr><th onClick={a}>A</th><th>B</th><th onClick={c}>C</th></tr>`).length, 2);
});

test("comentário e texto não contam", () => {
  assert.deepEqual(analisar(`// <th onClick={f}>Nome</th>\nconst a = 1;`), []);
  assert.deepEqual(analisar(`/* <th onClick={f}> */ const a = 1;`), []);
  assert.deepEqual(analisar(`const s = "<th onClick={f}>";`), []);
  assert.deepEqual(analisar(`<th title="onClick=">Nome</th>`), []);
});
