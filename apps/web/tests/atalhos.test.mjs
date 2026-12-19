// DUP-120: o filtro de teclas dos atalhos comuns (lib/atalhos.ts). DOM falso: só `closest` e `querySelector`.
import assert from "node:assert/strict";
import test from "node:test";
import { alvoDeTexto, camadaAberta, teclaLista, teclaSalvar, SELETOR_TEXTO, SELETOR_CAMADA, SELETOR_MODAL, CAMADA_POP, CAMADA_GAVETA } from "../src/lib/atalhos.ts";

// Casa um seletor simples do tipo `tag`, `[attr]`, `[attr]:not([attr="v"])`, `.a.b` ou `.a:not(.b)`.
function casa(el, parte) {
  const p = parte.trim();
  const nao = p.match(/^(.*):not\((.*)\)$/);
  if (nao) return casa(el, nao[1]) && !casa(el, nao[2]);
  const attr = p.match(/^\[([\w-]+)(?:="([^"]*)")?\]$/);
  if (attr) return attr[1] in (el.attrs ?? {}) && (attr[2] === undefined || el.attrs[attr[1]] === attr[2]);
  if (p.startsWith(".")) return p.slice(1).split(".").every((c) => el.classes?.includes(c));
  return el.tag === p;
}
const casaLista = (el, seletor) => seletor.split(",").some((s) => casa(el, s));
// Elemento falso com pai: `closest` sobe a árvore como no DOM.
const el = (tag, extra = {}, pai = null) => {
  const e = { tag, pai, ...extra };
  e.closest = (s) => { for (let x = e; x; x = x.pai) if (casaLista(x, s)) return x; return null; };
  return e;
};
const doc = (...abertos) => ({ querySelector: (s) => abertos.find((a) => casaLista(a, s)) ?? null });
const tecla = (key, extra = {}) => ({ key, ctrlKey: false, metaKey: false, target: el("body"), ...extra });

test("campos de texto e conteúdo editável contam como digitação", () => {
  for (const tag of ["input", "textarea", "select"]) assert.equal(alvoDeTexto({ target: el(tag) }), true, tag);
  const editavel = el("div", { attrs: { contenteditable: "" } });
  assert.equal(alvoDeTexto({ target: el("span", {}, editavel) }), true, "dentro de [contenteditable]");
  assert.equal(alvoDeTexto({ target: el("div", { attrs: { contenteditable: "false" } }) }), false, 'contenteditable="false" não');
  for (const tag of ["body", "button", "a"]) assert.equal(alvoDeTexto({ target: el(tag) }), false, tag);
  assert.equal(alvoDeTexto({ target: null }), false);
  assert.equal(alvoDeTexto({ target: {} }), false, "alvo sem closest (window)");
  assert.match(SELETOR_TEXTO, /contenteditable/);
});

test("camada aberta: paleta aberta e modal que não está saindo", () => {
  assert.equal(camadaAberta(doc()), false);
  assert.equal(camadaAberta(doc({ classes: ["modal-overlay"] })), true);
  assert.equal(camadaAberta(doc({ classes: ["modal-overlay", "saindo"] })), false, "modal fechando não segura a tecla");
  assert.equal(camadaAberta(doc({ classes: ["cmdk-overlay", "open"] })), true);
  assert.equal(camadaAberta(doc({ classes: ["cmdk-overlay"] })), false, "paleta fechada");
  assert.equal(SELETOR_CAMADA, ".cmdk-overlay.open, .modal-overlay:not(.saindo)");
});

test("camada aberta com extras (DUP-126): o menu e a gaveta só seguram a tecla de quem os pede", () => {
  const pop = { classes: ["pop", "open"] };
  const gaveta = { classes: ["drawer", "open"] };
  assert.equal(camadaAberta(doc(pop)), false, "sem extras o conjunto é o de sempre");
  assert.equal(camadaAberta(doc(gaveta)), false);
  assert.equal(camadaAberta(doc(pop), CAMADA_POP), true);
  assert.equal(camadaAberta(doc(gaveta), CAMADA_POP), false);
  assert.equal(camadaAberta(doc(gaveta), CAMADA_POP, CAMADA_GAVETA), true);
  assert.equal(camadaAberta(doc({ classes: ["drawer"] }), CAMADA_POP, CAMADA_GAVETA), false, "gaveta fechada");
  assert.equal(camadaAberta(doc({ classes: ["modal-overlay"] }), CAMADA_POP, CAMADA_GAVETA), true, "o conjunto base continua valendo");
  assert.equal(SELETOR_MODAL, ".modal-overlay:not(.saindo)");
  assert.equal(`${SELETOR_CAMADA}, ${CAMADA_POP}`, ".cmdk-overlay.open, .modal-overlay:not(.saindo), .pop.open", "o mesmo seletor que a tecla «?» tinha");
  assert.equal(`${SELETOR_CAMADA}, ${CAMADA_POP}, ${CAMADA_GAVETA}`, ".cmdk-overlay.open, .modal-overlay:not(.saindo), .pop.open, .drawer.open", "o mesmo que o Esc do aviso tinha");
});

test("Ctrl/⌘ S salva; Ctrl/⌘ Enter só quando a tela pede", () => {
  assert.equal(teclaSalvar(tecla("s", { ctrlKey: true }), false), "salvar");
  assert.equal(teclaSalvar(tecla("S", { metaKey: true }), false), "salvar", "Shift ou Caps Lock");
  assert.equal(teclaSalvar(tecla("s"), true), null, "sem Ctrl/⌘");
  assert.equal(teclaSalvar(tecla("Enter", { ctrlKey: true }), false), null);
  assert.equal(teclaSalvar(tecla("Enter", { ctrlKey: true }), true), "enter");
  assert.equal(teclaSalvar(tecla("Enter"), true), null);
  assert.equal(teclaSalvar(tecla("k", { ctrlKey: true }), true), null);
});

test("Ctrl/⌘ S vale mesmo digitando num campo (como antes)", () => {
  // teclaSalvar não olha o alvo: o atalho de salvar sempre funcionou de dentro dos campos
  assert.equal(teclaSalvar(tecla("s", { ctrlKey: true, target: el("input") }), false), "salvar");
});

test("lista: «/» busca e «N» novo fora de campo e sem camada aberta", () => {
  const tudo = { busca: true, novo: true };
  assert.equal(teclaLista(tecla("/"), tudo, doc()), "busca");
  assert.equal(teclaLista(tecla("n"), tudo, doc()), "novo");
  assert.equal(teclaLista(tecla("N"), tudo, doc()), "novo");
  assert.equal(teclaLista(tecla("n", { ctrlKey: true }), tudo, doc()), null, "Ctrl N é do navegador");
  assert.equal(teclaLista(tecla("n", { metaKey: true }), tudo, doc()), null);
  assert.equal(teclaLista(tecla("x"), tudo, doc()), null);
});

test("lista: nada ao digitar num campo ou com janela aberta", () => {
  const tudo = { busca: true, novo: true };
  for (const t of ["input", "textarea", "select"]) {
    assert.equal(teclaLista(tecla("n", { target: el(t) }), tudo, doc()), null, t);
    assert.equal(teclaLista(tecla("/", { target: el(t) }), tudo, doc()), null, t);
  }
  assert.equal(teclaLista(tecla("n", { target: el("div", { attrs: { contenteditable: "true" } }) }), tudo, doc()), null);
  assert.equal(teclaLista(tecla("n", { target: el("button") }), tudo, doc({ classes: ["modal-overlay"] })), null, "janela aberta");
  assert.equal(teclaLista(tecla("/"), tudo, doc({ classes: ["cmdk-overlay", "open"] })), null, "paleta aberta");
  assert.equal(teclaLista(tecla("n"), tudo, doc({ classes: ["modal-overlay", "saindo"] })), "novo", "janela saindo não segura");
});

test("lista: sem a ação (sem busca ou sem permissão de criar) a tecla passa", () => {
  assert.equal(teclaLista(tecla("/"), { busca: false, novo: true }, doc()), null);
  assert.equal(teclaLista(tecla("n"), { busca: true, novo: false }, doc()), null);
});
