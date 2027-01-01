import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import ts from "typescript";

// Regra de layout da linha de produto (docs/DESIGN-UI.md §2): compila o componente real e confere o que sai dele e o CSS.
const origem = readFileSync(new URL("../src/ui/LinhaProduto.tsx", import.meta.url), "utf8");
const js = ts.transpileModule(origem, { compilerOptions: { jsx: ts.JsxEmit.React, module: ts.ModuleKind.CommonJS } }).outputText;
const modulo = { exports: {} };
const FotoProduto = ({ id }) => React.createElement("span", { "data-foto": id ?? "sem" });
new Function("module", "exports", "require", "React", js)(modulo, modulo.exports, (m) => (m === "react" ? React : { FotoProduto }), React);
const { LinhaProduto, juntar } = modulo.exports;
const { comUnidade } = await import("../src/lib/numeros.ts");
const html = (props) => renderToStaticMarkup(React.createElement(LinhaProduto, props));
const colunas = [{ titulo: "Quantidade", valor: "30" }, { titulo: "Preço", valor: "R$ 27,90" }, { titulo: "Total", valor: "R$ 837,00" }];

test("cada número sai com o próprio título (dt/dd) e só o último é o total à direita", () => {
  const h = html({ nome: "Arroz Tipo 1 5 kg", foto: "f1", colunas });
  assert.match(h, /^<li class="lp /);
  assert.match(h, /data-foto="f1"/);
  assert.equal((h.match(/<dt>/g) ?? []).length, 3);
  assert.match(h, /<dt>Quantidade<\/dt><dd>30<\/dd>/);
  assert.equal((h.match(/lp-fim/g) ?? []).length, 1);
  assert.match(h, /lp-fim [^"]*"><dt>Total<\/dt>/);
  assert.doesNotMatch(h, /×/);
});

test("coluna oculta some; sem foto entra o quadro; com o controle ninguém vira total", () => {
  const h = html({ nome: "Feijão", colunas: [colunas[0], false, null], controle: React.createElement("button", null, "Adicionar"), como: "div" });
  assert.match(h, /^<div class="lp lp-com-controle/);
  assert.match(h, /data-foto="sem"/);
  assert.equal((h.match(/<dt>/g) ?? []).length, 1);
  assert.doesNotMatch(h, /lp-fim/);
  assert.match(h, /<\/dl><div class="lp-controle"><button>Adicionar<\/button><\/div>/);
});

test("a segunda linha junta só o que existe", () => {
  assert.equal(juntar("", null, false, undefined), null);
  assert.equal(renderToStaticMarkup(React.createElement("p", null, juntar("789", "", "Azul"))), "<p>789 · Azul</p>");
});

test("«un» não se escreve; outra unidade vai junto do número", () => {
  for (const un of ["un", "UN", "und", "Unid.", "", null, undefined]) assert.equal(comUnidade("30", un), "30");
  assert.equal(comUnidade("12,5", "kg"), "12,5 kg");
  assert.equal(comUnidade("3", "cx"), "3 cx");
});

test("número nunca é cortado: as colunas quebram de linha e o valor não usa reticências", () => {
  const css = readFileSync(new URL("../src/ui/linha-produto.css", import.meta.url), "utf8");
  const regra = (sel) => css.split("\n").find((l) => l.startsWith(`${sel} {`)) ?? "";
  assert.match(regra(".lp-cols"), /flex-wrap: wrap/);
  assert.match(regra(".lp-col dd"), /white-space: nowrap/);
  assert.match(regra(".lp-col.lp-fim"), /margin-left: auto/);
  for (const l of css.split("\n").filter((x) => x.startsWith(".lp-col"))) assert.doesNotMatch(l, /ellipsis|overflow: hidden|line-clamp/);
});
