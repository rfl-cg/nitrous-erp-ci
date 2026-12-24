import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import ts from "typescript";

// Compila o componente real (ui/GatilhoMais.tsx) e confere o HTML que as 17 telas escreviam à mão (DUP-215).
const origem = readFileSync(new URL("../src/ui/GatilhoMais.tsx", import.meta.url), "utf8");
const js = ts.transpileModule(origem, { compilerOptions: { jsx: ts.JsxEmit.React, module: ts.ModuleKind.CommonJS } }).outputText;
const modulo = { exports: {} };
// O ícone vira um <svg class> simples: o que importa é a posição e a classe `ic`, não o desenho.
const icone = ({ className }) => React.createElement("svg", { className });
new Function("module", "exports", "require", "React", js)(modulo, modulo.exports, (id) => (id === "@phosphor-icons/react" ? { DotsThree: icone } : {}), React);
const { gatilhoMais } = modulo.exports;

const render = (opcoes, open = false) => renderToStaticMarkup(gatilhoMais(opcoes)({ toggle: () => {}, ref: { current: null }, open }));
const IC = '<svg class="ic"></svg>';

test("sem opções: «Mais ações» em btn ghost, sem testid nem aria-label", () => {
  assert.equal(render(), `<button class="btn ghost" aria-expanded="false">${IC}Mais ações</button>`);
  assert.equal(render({}, true), `<button class="btn ghost" aria-expanded="true">${IC}Mais ações</button>`);
});

test("rotulo «Mais» (Cadastros, Itens e Estoque)", () => {
  assert.equal(render({ rotulo: "Mais" }), `<button class="btn ghost" aria-expanded="false">${IC}Mais</button>`);
});

test("contagem acrescenta « (N)» só quando maior que zero", () => {
  assert.equal(render({ contagem: 3 }), `<button class="btn ghost" aria-expanded="false">${IC}Mais ações (3)</button>`);
  assert.equal(render({ contagem: 0 }), `<button class="btn ghost" aria-expanded="false">${IC}Mais ações</button>`);
  assert.equal(render({ contagem: undefined }), `<button class="btn ghost" aria-expanded="false">${IC}Mais ações</button>`);
});

test("testid e classe (botão do lote e «Mais ações» dos boletos)", () => {
  assert.equal(
    render({ rotulo: "Ações", testid: "lote-acoes", classe: "btn" }),
    `<button class="btn" aria-expanded="false" data-testid="lote-acoes">${IC}Ações</button>`,
  );
  assert.equal(render({ testid: "mais-acoes-boletos" }), `<button class="btn ghost" aria-expanded="false" data-testid="mais-acoes-boletos">${IC}Mais ações</button>`);
});

test("soIcone: sem texto e com aria-label igual ao rótulo", () => {
  assert.equal(render({ soIcone: true }), `<button class="btn ghost" aria-expanded="false" aria-label="Mais ações">${IC}</button>`);
  assert.equal(render({ soIcone: true, contagem: 2 }), `<button class="btn ghost" aria-expanded="false" aria-label="Mais ações">${IC}</button>`);
});
