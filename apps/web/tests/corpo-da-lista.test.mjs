import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import ts from "typescript";

// Compila os componentes reais (ui/CorpoDaLista.tsx e ui/ErroCarregar.tsx) e confere o HTML da escada que as telas escreviam à mão (DUP-219).
function carregar(arquivo, requires) {
  const origem = readFileSync(new URL(`../src/ui/${arquivo}`, import.meta.url), "utf8");
  const js = ts.transpileModule(origem, { compilerOptions: { jsx: ts.JsxEmit.React, module: ts.ModuleKind.CommonJS } }).outputText;
  const modulo = { exports: {} };
  new Function("module", "exports", "require", "React", js)(modulo, modulo.exports, (id) => requires[id] ?? {}, React);
  return modulo.exports;
}

// Peças que não importam ao teste: o ícone vira <svg class>, o Empty um <div class="empty-state"> com título, texto e ação, o Spinner o <span> real.
const h = React.createElement;
const Empty = ({ icon, title, text, action }) => h("div", { className: "empty-state" }, icon, h("b", null, title), text && h("p", null, text), action);
const Spinner = () => h("span", { className: "spinner", role: "status", "aria-label": "Carregando" });
const erroLib = { codigoDoErroApi: () => undefined, ehNaoEncontrado: () => false, ehSemPermissao: () => false, msgErroLeitura: (e, padrao) => (e instanceof Error && e.message) || padrao };
const ErroCarregarMod = carregar("ErroCarregar.tsx", {
  "@phosphor-icons/react": { Warning: ({ className }) => h("svg", { className }) },
  "@tanstack/react-router": { Link: "a" },
  "../lib/offline/rede": { ehQuedaDeRede: () => false },
  "../lib/erro": erroLib,
  "./ui": { Empty },
  "./CodigoDoErro": { CodigoDoErro: () => null }, // OBS-08: sem código, não desenha nada
});
const { ErroCarregar, estadoDaLista } = ErroCarregarMod;
const { CorpoDaLista } = carregar("CorpoDaLista.tsx", { "./ErroCarregar": ErroCarregarMod, "./ui": { Spinner } });

const refetch = () => {};
const carregando = { isLoading: true, isError: false, data: undefined, error: null, refetch };
const falhou = { isLoading: false, isError: true, data: undefined, error: new Error("Servidor fora do ar"), refetch };
const falhouComCache = { isLoading: false, isError: true, data: [1], error: new Error("x"), refetch };
const vazia = { isLoading: false, isError: false, data: [], error: null, refetch };
const cheia = { isLoading: false, isError: false, data: [1, 2], error: null, refetch };

const itensDe = (q) => q.data ?? [];
const VAZIO = h(Empty, { title: "Nenhum boleto" });
const render = (el) => renderToStaticMarkup(el);

// A escada que as telas escreviam à mão, como estava antes do DUP-219.
const escadaAntiga = (q, oque) =>
  q.isLoading ? h(Spinner) : estadoDaLista(q, false) === "erro" ? h(ErroCarregar, { q, oque }) : itensDe(q).length === 0 ? VAZIO : h("ul", null, itensDe(q).map((i) => h("li", { key: i }, i)));
const escadaNova = (q, oque, extra = {}) =>
  h(CorpoDaLista, { q, oque, vazio: itensDe(q).length === 0 ? VAZIO : null, ...extra }, h("ul", null, itensDe(q).map((i) => h("li", { key: i }, i))));

test("os quatro estados saem com o mesmo HTML da escada escrita à mão", () => {
  for (const q of [carregando, falhou, falhouComCache, vazia, cheia]) {
    assert.equal(render(escadaNova(q, "os boletos")), render(escadaAntiga(q, "os boletos")));
  }
});

test("carregando: o Spinner; com `carregando`, o nó da tela no lugar dele", () => {
  assert.equal(render(escadaNova(carregando, "os boletos")), '<span class="spinner" role="status" aria-label="Carregando"></span>');
  assert.equal(render(escadaNova(carregando, "os boletos", { carregando: h("i", null, "…") })), "<i>…</i>");
  // `carregando` só vale no degrau carregando
  assert.equal(render(escadaNova(cheia, "os boletos", { carregando: h("i", null, "…") })), "<ul><li>1</li><li>2</li></ul>");
});

test("erro sem dado em cache: ErroCarregar com «Tentar novamente» e o título com `oque`", () => {
  const html = render(escadaNova(falhou, "os boletos"));
  assert.match(html, /^<div class="erro-carregar" role="alert">/);
  assert.match(html, /Não foi possível carregar os boletos/);
  assert.match(html, /Servidor fora do ar/);
  assert.match(html, /<button type="button" class="btn">Tentar novamente<\/button>/);
});

test("erro com dado em cache: a lista antiga continua (quem avisa é o AvisoAtualizar, fora do componente)", () => {
  assert.equal(render(escadaNova(falhouComCache, "os boletos")), "<ul><li>1</li></ul>");
});

test("vazio: o nó da tela; `null` ou `false` cai no conteúdo", () => {
  assert.equal(render(escadaNova(vazia, "os boletos")), '<div class="empty-state"><b>Nenhum boleto</b></div>');
  assert.equal(render(h(CorpoDaLista, { q: vazia, oque: "x", vazio: null }, h("p", null, "ok"))), "<p>ok</p>");
  assert.equal(render(h(CorpoDaLista, { q: vazia, oque: "x", vazio: false }, h("p", null, "ok"))), "<p>ok</p>");
  assert.equal(render(h(CorpoDaLista, { q: cheia, oque: "x" }, h("p", null, "ok"))), "<p>ok</p>");
});

test("erro e carregando vêm antes do vazio", () => {
  const vazio = h("em", null, "vazio");
  assert.match(render(h(CorpoDaLista, { q: falhou, oque: "x", vazio }, "c")), /erro-carregar/);
  assert.match(render(h(CorpoDaLista, { q: carregando, oque: "x", vazio }, "c")), /spinner/);
});

test("conteúdo em função só roda no degrau «conteúdo»", () => {
  let chamadas = 0;
  const corpo = () => (chamadas++, h("p", null, "pronto"));
  for (const q of [carregando, falhou]) render(h(CorpoDaLista, { q, oque: "x" }, corpo));
  render(h(CorpoDaLista, { q: vazia, oque: "x", vazio: VAZIO }, corpo));
  assert.equal(chamadas, 0);
  assert.equal(render(h(CorpoDaLista, { q: cheia, oque: "x" }, corpo)), "<p>pronto</p>");
  assert.equal(chamadas, 1);
});
