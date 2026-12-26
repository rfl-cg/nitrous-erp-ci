// Testa o scripts/check-th-vazio.mjs com código sintético bom e ruim. Rode: node --test scripts/check-th-vazio.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { analisar } from "./check-th-vazio.mjs";

test("código bom passa: texto, filho, ThAcoes, ThVazio, aria-label e aria-hidden", () => {
  assert.deepEqual(analisar(`<tr><th>Nome</th><th className="r">Valor</th></tr>`), []);
  assert.deepEqual(analisar(`<th><input type="checkbox" aria-label="Selecionar todos" /></th>`), []);
  assert.deepEqual(analisar(`<th>{c.label}</th>`), []);
  assert.deepEqual(analisar(`<ThAcoes /><ThAcoes style={{ width: 30 }} rotulo="Reordenar" /><ThVazio />`), []);
  assert.deepEqual(analisar(`<th aria-hidden="true" />`), []);
  assert.deepEqual(analisar(`<th aria-label="Ações" />`), []);
  assert.deepEqual(analisar(`<th aria-label="Ações"></th>`), []);
  assert.deepEqual(analisar(`<thead><tr></tr></thead>`), []);
});

test("comentário e texto entre aspas não contam", () => {
  assert.deepEqual(analisar(`// <th />\nconst a = 1;`), []);
  assert.deepEqual(analisar(`/* <th></th> */ const a = 1;`), []);
});

test("as formas vazias reprovam, com a linha certa", () => {
  const a = analisar("const x = 1;\n<tr><th>A</th><th /></tr>");
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
  assert.equal(analisar(`<th/>`).length, 1);
  assert.equal(analisar(`<th></th>`).length, 1);
  assert.equal(analisar(`<th>\n</th>`).length, 1);
  assert.equal(analisar(`<th style={{ width: 30 }} />`).length, 1);
  assert.equal(analisar(`<th className="r"></th>`).length, 1);
  assert.equal(analisar(`{podeEditar && <th />}`).length, 1);
  assert.equal(analisar(`<th\n  style={{ width: 40 }}\n/>`).length, 1);
});

test("vários na mesma linha contam um por um", () => {
  assert.equal(analisar(`<tr><th /><th>A</th><th></th></tr>`).length, 2);
});

test("`>` dentro de atributo não esconde o `<th>` vazio (A11Y-17)", () => {
  assert.equal(analisar(`<th style={{ a: b > c }} />`).length, 1);
  assert.equal(analisar(`<th onClick={() => ordenar(x)} />`).length, 1);
  assert.equal(analisar(`<th title="a > b"></th>`).length, 1);
  assert.equal(analisar(`<th className={n > 2 ? "r" : ""}\n/>`).length, 1);
  assert.deepEqual(analisar(`<th style={{ a: b > c }} aria-label="Ações" />`), []);
  assert.deepEqual(analisar(`<th onClick={() => ordenar(x)}>Nome</th>`), []);
  assert.deepEqual(analisar(`<th title="a > b">Nome</th>`), []);
});

test("sem teto: o `<th />` em qualquer pasta reprova e `<thead>` não é `<th>`", () => {
  assert.equal(analisar(`<thead><tr><th>A</th><th /></tr></thead>`).length, 1);
  assert.deepEqual(analisar(`<thead></thead>`), []);
  assert.deepEqual(analisar(`<th>{x > 1 ? "a" : "b"}</th>`), []);
});

test("cabeçalho só com espaço, `&nbsp;`, `{\" \"}`, comentário ou elemento vazio também reprova (A11Y-18)", () => {
  assert.equal(analisar(`<th>&nbsp;</th>`).length, 1);
  assert.equal(analisar(`<th>&#160;</th>`).length, 1);
  assert.equal(analisar(`<th> &nbsp; {" "} </th>`).length, 1);
  assert.equal(analisar(`<th>{" "}</th>`).length, 1);
  assert.equal(analisar(`<th>{""}</th>`).length, 1);
  assert.equal(analisar(`<th>{''}</th>`).length, 1);
  assert.equal(analisar(`<th>{/* c */}</th>`).length, 1);
  assert.equal(analisar(`<th>{/* a */}{/* b */}</th>`).length, 1);
  assert.equal(analisar(`<th><></></th>`).length, 1);
  assert.equal(analisar(`<th><span /></th>`).length, 1);
  assert.equal(analisar(`<th><span></span></th>`).length, 1);
  assert.equal(analisar(`<th><span className="x"></span></th>`).length, 1);
  assert.equal(analisar(`<th><span>&nbsp;</span></th>`).length, 1);
  assert.equal(analisar(`<th><div><span aria-hidden="true" /></div></th>`).length, 1);
  assert.equal(analisar(`<th className="r" onClick={() => f()}><span onClick={() => g(a > b)} /></th>`).length, 1);
  const a = analisar("<tr>\n<th>A</th>\n<th>\n  &nbsp;\n</th></tr>");
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 3);
});

test("nome de verdade continua passando (A11Y-18)", () => {
  assert.deepEqual(analisar(`<th><span className="sr-only">Ações</span></th>`), []);
  assert.deepEqual(analisar(`<th><span aria-label="Ações" /></th>`), []);
  assert.deepEqual(analisar(`<th><span aria-label="Ações"></span></th>`), []);
  assert.deepEqual(analisar(`<th><Icone /></th>`), []); // componente: pode renderizar texto
  assert.deepEqual(analisar(`<th><ThAcoes /></th>`), []);
  assert.deepEqual(analisar(`<th>{" "}Nome</th>`), []);
  assert.deepEqual(analisar(`<th>&nbsp;Nome</th>`), []);
  assert.deepEqual(analisar(`<th><span />{c.label}</th>`), []);
  assert.deepEqual(analisar(`<th><>Nome</></th>`), []);
  assert.deepEqual(analisar(`<th>{/* c */}Nome</th>`), []);
  assert.deepEqual(analisar(`<th><span /><span className="sr-only">Ações</span></th>`), []);
  assert.deepEqual(analisar(`<th><span>{t("x")}</span></th>`), []);
  assert.deepEqual(analisar(`<th><input type="checkbox" /></th>`), []); // filho de formulário: fora do escopo desta guarda
  assert.deepEqual(analisar(`<th aria-hidden="true"><span /></th>`), []);
});
