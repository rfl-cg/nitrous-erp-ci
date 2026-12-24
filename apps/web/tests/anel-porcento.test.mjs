import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import ts from "typescript";

// Compila o componente real (ui/AnelPorcento.tsx) e confere o SVG que as 3 telas já geravam.
const origem = readFileSync(new URL("../src/ui/AnelPorcento.tsx", import.meta.url), "utf8");
const js = ts.transpileModule(origem, { compilerOptions: { jsx: ts.JsxEmit.React, module: ts.ModuleKind.CommonJS } }).outputText;
const modulo = { exports: {} };
new Function("module", "exports", "require", "React", js)(modulo, modulo.exports, () => ({}), React);
const { AnelPorcento } = modulo.exports;

const C = 2 * Math.PI * 15;
const render = (pct, className = "ring", testid) => renderToStaticMarkup(React.createElement(AnelPorcento, { pct, className, testid }));
const esperado = (className, dash, texto, testid = "") =>
  `<svg class="${className}" viewBox="0 0 38 38" aria-hidden="true"${testid}>` +
  `<circle class="bg" cx="19" cy="19" r="15"></circle>` +
  `<circle class="fg" cx="19" cy="19" r="15" stroke-dasharray="${dash} ${C}"></circle>` +
  `<text x="19" y="22" text-anchor="middle">${texto}%</text></svg>`;

test("0, 37 e 100", () => {
  assert.equal(render(0), esperado("ring", 0, "0"));
  assert.equal(render(37), esperado("ring", (C * 37) / 100, "37"));
  assert.equal(render(100), esperado("ring", C, "100"));
});

test("limita acima de 100 e abaixo de 0", () => {
  assert.equal(render(140), esperado("ring", C, "100"));
  assert.equal(render(-5), esperado("ring", 0, "0"));
});

test("arredonda o texto e mantém o traço exato", () => {
  assert.equal(render(33.6), esperado("ring", (C * 33.6) / 100, "34"));
});

test("className e data-testid (Curva ABC)", () => {
  assert.equal(render(50, "rel-anel", "rel-anel"), esperado("rel-anel", (C * 50) / 100, "50", ' data-testid="rel-anel"'));
  assert.ok(render(10, "ring verde").startsWith('<svg class="ring verde" viewBox'));
  assert.ok(!render(10).includes("data-testid"));
});
