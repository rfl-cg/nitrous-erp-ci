import assert from "node:assert/strict";
import test from "node:test";
import { anotarClique, cliqueFoiDoTeclado, teclaNoMenu } from "../src/ui/useAbasTeclado.ts";

// A11Y-30: teclado do menu suspenso aberto pelo teclado. DOM falso: cada item sabe a sua posição, o foco que recebe e se
// é um dos controles que usam as setas para si.

function item(pos, feito, proprias = false) {
  return {
    pos,
    focus: () => feito.push(pos),
    matches: () => proprias,
    compareDocumentPosition: (outro) => (outro.pos < pos ? 2 : 4),
  };
}
function menu(n = 3, proprias = []) {
  const feito = [];
  return { feito, itens: Array.from({ length: n }, (_, i) => item(i, feito, proprias.includes(i))) };
}
function teclar(itens, alvo, key, extra = {}) {
  const e = { key, target: alvo, prevenido: false, preventDefault() { this.prevenido = true; this.defaultPrevented = true; }, ...extra };
  return { fecha: teclaNoMenu(e, itens), prevenido: e.prevenido };
}

test("setas com volta, Home e End levam o foco; o menu não fecha", () => {
  for (const [tecla, de, para] of [["ArrowDown", 0, 1], ["ArrowDown", 2, 0], ["ArrowUp", 0, 2], ["ArrowRight", 1, 2], ["ArrowLeft", 1, 0], ["Home", 2, 0], ["End", 0, 2]]) {
    const { feito, itens } = menu();
    assert.deepEqual(teclar(itens, itens[de], tecla), { fecha: false, prevenido: true }, tecla);
    assert.deepEqual(feito, [para], tecla);
  }
});

test("campo que usa as setas para si, modificador, outra tecla ou tecla já tratada: o menu não mexe", () => {
  const campo = menu(3, [1]);
  assert.equal(teclar(campo.itens, campo.itens[1], "ArrowDown").prevenido, false);
  const { feito, itens } = menu();
  for (const mod of ["altKey", "ctrlKey", "metaKey", "shiftKey", "defaultPrevented"]) assert.equal(teclar(itens, itens[0], "ArrowDown", { [mod]: true }).prevenido, false, mod);
  for (const tecla of ["Enter", " ", "a", "Escape"]) assert.equal(teclar(itens, itens[0], tecla).prevenido, false, tecla);
  assert.deepEqual([...campo.feito, ...feito], []);
});

test("Tab só fecha quando passa de uma das pontas", () => {
  const { itens } = menu();
  assert.deepEqual(teclar(itens, itens[2], "Tab"), { fecha: true, prevenido: true });
  assert.deepEqual(teclar(itens, itens[0], "Tab", { shiftKey: true }), { fecha: true, prevenido: true });
  assert.deepEqual(teclar(itens, itens[0], "Tab"), { fecha: false, prevenido: false });
  assert.deepEqual(teclar(itens, itens[2], "Tab", { shiftKey: true }), { fecha: false, prevenido: false });
  for (const mod of ["altKey", "ctrlKey", "metaKey"]) assert.equal(teclar(itens, itens[2], "Tab", { [mod]: true }).fecha, false, mod);
  assert.equal(teclar([], itens[0], "Tab").fecha, false);
});

test("Tab numa data na ponta fica com o navegador (dia, mês, ano); as setas também", () => {
  const { feito, itens } = menu();
  const data = { ...item(2, feito), matches: (s) => s.includes('input[type="date"]') || s.startsWith('input:not') };
  itens[2] = data;
  assert.deepEqual(teclar(itens, data, "Tab"), { fecha: false, prevenido: false });
  assert.deepEqual(teclar(itens, data, "ArrowDown"), { fecha: false, prevenido: false });
});

test("Tab num diálogo: vale mesmo que a armadilha de foco já o tenha tratado", () => {
  const { itens } = menu();
  assert.equal(teclar(itens, itens[2], "Tab", { defaultPrevented: true }).fecha, true);
});

test("Tab a partir de um elemento fora da ordem do Tab (rádio focado pela seta) usa a posição", () => {
  const { feito, itens } = menu();
  assert.equal(teclar(itens, item(1.5, feito), "Tab").fecha, false);
  assert.equal(teclar(itens, item(9, feito), "Tab").fecha, true);
});

test("menu de um item só: o Tab fecha nos dois sentidos", () => {
  const { itens } = menu(1);
  assert.equal(teclar(itens, itens[0], "Tab").fecha, true);
  assert.equal(teclar(itens, itens[0], "Tab", { shiftKey: true }).fecha, true);
});

test("clique do teclado é o sem ponteiro; o `.click()` do código não muda o que o gesto disse", () => {
  anotarClique({ isTrusted: true, detail: 0 });
  assert.equal(cliqueFoiDoTeclado(), true);
  anotarClique({ isTrusted: true, detail: 1 });
  assert.equal(cliqueFoiDoTeclado(), false);
  anotarClique({ isTrusted: false, detail: 0 });
  assert.equal(cliqueFoiDoTeclado(), false);
});
