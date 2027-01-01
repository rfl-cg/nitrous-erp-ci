import assert from "node:assert/strict";
import test from "node:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { abaDoTab, indiceDaAba, useAbasTeclado } from "../src/ui/useAbasTeclado.ts";

// A11Y-28: abas pelo teclado (WAI-ARIA, ativação automática). A escolha do próximo índice é pura; o gancho é chamado num
// render de servidor e exercitado com um DOM falso (só `querySelectorAll`, `focus`, `click` e `activeElement`).

test("setas andam e dão a volta; Home e End vão às pontas", () => {
  assert.equal(indiceDaAba("ArrowRight", 0, 3), 1);
  assert.equal(indiceDaAba("ArrowRight", 2, 3), 0);
  assert.equal(indiceDaAba("ArrowLeft", 1, 3), 0);
  assert.equal(indiceDaAba("ArrowLeft", 0, 3), 2);
  assert.equal(indiceDaAba("Home", 2, 3), 0);
  assert.equal(indiceDaAba("End", 0, 3), 2);
});

test("outra tecla, ou foco fora das abas, não é das abas", () => {
  for (const tecla of ["ArrowUp", "ArrowDown", "Enter", " ", "Tab", "a"]) assert.equal(indiceDaAba(tecla, 0, 3), null);
  assert.equal(indiceDaAba("ArrowRight", -1, 3), null);
  assert.equal(indiceDaAba("Home", 0, 0), null);
});

test("o Tab para na aba selecionada; sem seleção válida, na primeira", () => {
  assert.equal(abaDoTab(["a", "b"], "b"), "b");
  assert.equal(abaDoTab(["a", "b"], "x"), "a");
  assert.equal(abaDoTab(["a", "b"], null), "a");
  assert.equal(abaDoTab([], "a"), undefined);
});

function gancho(valores, selecionada, comPainel, soFoco) {
  let r;
  const Sonda = () => { r = useAbasTeclado(valores, selecionada, comPainel, soFoco); return null; };
  renderToStaticMarkup(createElement(Sonda));
  return r;
}

test("só a selecionada fica no Tab; com painel, a selecionada o controla e o painel tem o nome dela", () => {
  const sem = gancho(["a", "b"], "b");
  assert.equal(sem.aba("a").tabIndex, -1);
  assert.equal(sem.aba("b").tabIndex, 0);
  assert.equal("id" in sem.aba("b"), false);
  const com = gancho(["a", "b"], "b", true);
  assert.equal(com.aba("b")["aria-controls"], com.painel.id);
  assert.equal(com.aba("a")["aria-controls"], undefined);
  assert.equal(com.painel.role, "tabpanel");
  assert.equal(com.painel["aria-labelledby"], com.aba("b").id);
});

function teclar(abas, atual, key, extra = {}) {
  const feito = [];
  const botoes = [0, 1, 2].map((i) => ({ focus: () => feito.push(`foco ${i}`), click: () => feito.push(`clique ${i}`) }));
  const e = { key, target: botoes[atual] ?? {}, currentTarget: { querySelectorAll: () => botoes }, prevenido: false, preventDefault() { this.prevenido = true; }, ...extra };
  abas.lista.onKeyDown(e);
  return { feito, prevenido: e.prevenido };
}

test("a tecla foca e clica a aba de destino, sem rolar a página", () => {
  const abas = gancho(["a", "b", "c"], "a");
  assert.deepEqual(teclar(abas, 0, "ArrowRight"), { feito: ["foco 1", "clique 1"], prevenido: true });
  assert.deepEqual(teclar(abas, 0, "End"), { feito: ["foco 2", "clique 2"], prevenido: true });
  assert.deepEqual(teclar(abas, 0, "Home"), { feito: [], prevenido: true }); // já está nela
});

test("com modificador (Alt+← volta a página), ou outra tecla, nada acontece", () => {
  const abas = gancho(["a", "b", "c"], "a");
  for (const mod of ["altKey", "ctrlKey", "metaKey", "shiftKey"]) assert.deepEqual(teclar(abas, 0, "ArrowRight", { [mod]: true }), { feito: [], prevenido: false });
  assert.deepEqual(teclar(abas, 0, "Enter"), { feito: [], prevenido: false });
});

test("aba que é rota: a lista nova devolve o foco à aba escolhida, uma vez, e nunca tira o foco de um campo", () => {
  const corpo = {};
  const campo = { tagName: "INPUT", isConnected: true };
  let focos = 0;
  const botao = { focus: () => focos++ };
  globalThis.document = { body: corpo, activeElement: campo };
  try {
    teclar(gancho(["/x", "/y", "/z"], "/x"), 0, "ArrowRight");
    const nova = gancho(["/x", "/y", "/z"], "/y"); // a tela de destino monta outra lista
    nova.aba("/y").ref(botao);
    assert.equal(focos, 0); // o foco está num campo
    globalThis.document.activeElement = corpo;
    nova.aba("/x").ref(botao); // não é a escolhida
    gancho(["outra", "lista"], "outra").aba("outra").ref(botao);
    assert.equal(focos, 0);
    nova.aba("/y").ref(botao);
    nova.aba("/y").ref(botao);
    assert.equal(focos, 1);
  } finally {
    delete globalThis.document;
  }
});

test("aba que sai da tela: a seta só leva o foco (Enter ou Espaço abrem), e as vizinhas seguem automáticas", () => {
  const abas = gancho(["a", "b", "c"], "a", false, ["b"]);
  assert.deepEqual(teclar(abas, 0, "ArrowRight"), { feito: ["foco 1"], prevenido: true });
  assert.deepEqual(teclar(abas, 1, "ArrowRight"), { feito: ["foco 2", "clique 2"], prevenido: true });
});

test("clique ou toque depois da tecla: o foco não volta para a aba", () => {
  const corpo = {};
  let focos = 0;
  let toque;
  globalThis.document = { body: corpo, activeElement: corpo, addEventListener: (tipo, fn) => { if (tipo === "pointerdown") toque = fn; } };
  try {
    teclar(gancho(["/x", "/y", "/z"], "/x"), 0, "ArrowRight");
    toque();
    gancho(["/x", "/y", "/z"], "/y").aba("/y").ref({ focus: () => focos++ });
    assert.equal(focos, 0);
  } finally {
    delete globalThis.document;
  }
});
