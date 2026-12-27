import assert from "node:assert/strict";
import test from "node:test";
import { linhaClicavel } from "../src/ui/linhaClicavel.ts";

// A11Y-03: linha de lista que abre também pelo teclado. DOM falso: só `closest`, `contains` e `preventDefault`.
const linha = { contains: (x) => x === linha || x === botao || x === celula };
const botao = { closest: (s) => (s.includes("button") ? botao : null) };
linha.closest = () => null;
const celula = { closest: () => null };
const fora = { closest: (s) => (s.includes(".pop") ? fora : null) }; // item de menu em portal

function evento(extra) {
  const e = { currentTarget: linha, target: linha, key: "", prevenido: false, preventDefault() { this.prevenido = true; }, ...extra };
  return e;
}
function aberturas() {
  let n = 0;
  return { props: linhaClicavel(() => n++), get n() { return n; } };
}

test("devolve foco por Tab", () => assert.equal(linhaClicavel(() => {}).tabIndex, 0));

test("clique na linha ou numa célula abre", () => {
  const a = aberturas();
  a.props.onClick(evento());
  a.props.onClick(evento({ target: celula }));
  assert.equal(a.n, 2);
});

test("Enter e Espaço abrem; Espaço não rola a página", () => {
  const a = aberturas();
  const enter = evento({ key: "Enter" });
  const espaco = evento({ key: " " });
  a.props.onKeyDown(enter);
  a.props.onKeyDown(espaco);
  assert.equal(a.n, 2);
  assert.equal(espaco.prevenido, true);
});

test("outra tecla, ou com Ctrl/Meta/Alt, não abre", () => {
  const a = aberturas();
  for (const key of ["a", "Tab", "Escape", "ArrowDown"]) a.props.onKeyDown(evento({ key }));
  a.props.onKeyDown(evento({ key: "Enter", ctrlKey: true }));
  a.props.onKeyDown(evento({ key: "Enter", metaKey: true }));
  assert.equal(a.n, 0);
});

test("botão interno não abre a linha, nem no clique nem no Enter/Espaço", () => {
  const a = aberturas();
  a.props.onClick(evento({ target: botao }));
  const enter = evento({ key: "Enter", target: botao });
  a.props.onKeyDown(enter);
  a.props.onKeyDown(evento({ key: " ", target: botao }));
  assert.equal(a.n, 0);
  assert.equal(enter.prevenido, false);
});

test("alvo fora da linha (menu em portal) não abre, nem por clique nem por Enter", () => {
  const a = aberturas();
  a.props.onClick(evento({ target: fora }));
  a.props.onKeyDown(evento({ key: "Enter", target: fora }));
  assert.equal(a.n, 0);
});

test("tecla repetida ou com Shift não abre", () => {
  const a = aberturas();
  a.props.onKeyDown(evento({ key: "Enter", repeat: true }));
  a.props.onKeyDown(evento({ key: "Enter", shiftKey: true }));
  assert.equal(a.n, 0);
});
