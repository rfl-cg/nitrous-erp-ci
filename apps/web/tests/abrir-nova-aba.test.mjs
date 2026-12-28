import assert from "node:assert/strict";
import test from "node:test";
import { abrirNovaAba } from "../src/lib/format.ts";
import { avisoPopupBloqueado, MSG_POPUP_BLOQUEADO } from "../src/lib/novaAba.ts";

// DUP-162: window falso. Como o navegador de verdade, "noopener" na lista de recursos faz open devolver null.
function ambiente({ aberta = true } = {}) {
  const log = { abriu: [], assign: [] };
  const w = { opener: "janela-original" };
  globalThis.window = {
    open: (...a) => (log.abriu.push(a), !aberta || /noopener/.test(a[2] ?? "") ? null : w),
    location: { assign: (u) => log.assign.push(u) },
  };
  return { log, w };
}

test("abre sem noopener na lista, corta o opener e não chama seBloqueada", () => {
  const { log, w } = ambiente();
  let bloqueada = false;
  const r = abrirNovaAba("/x", { seBloqueada: () => (bloqueada = true) });
  assert.deepEqual(log.abriu, [["/x", "_blank"]]);
  assert.equal(r, w);
  assert.equal(w.opener, null);
  assert.equal(bloqueada, false);
  assert.deepEqual(log.assign, []);
});

test("bloqueada chama seBloqueada com a URL e devolve null", () => {
  ambiente({ aberta: false });
  let url = "";
  assert.equal(abrirNovaAba("/x", { seBloqueada: (u) => (url = u) }), null);
  assert.equal(url, "/x");
});

test("bloqueada sem seBloqueada cai na mesma aba", () => {
  const { log } = ambiente({ aberta: false });
  abrirNovaAba("/x");
  assert.deepEqual(log.assign, ["/x"]);
});

test("semNoopener mantém o opener", () => {
  const { w } = ambiente();
  abrirNovaAba("/x", { semNoopener: true });
  assert.equal(w.opener, "janela-original");
});

// DUP-169: o aviso fica na tela em vez de levar a pessoa para a URL.
test("avisoPopupBloqueado: bloqueada avisa com o toast e não navega", () => {
  const { log } = ambiente({ aberta: false });
  const avisos = [];
  abrirNovaAba("/x", { seBloqueada: avisoPopupBloqueado((m, t) => avisos.push([m, t])) });
  assert.deepEqual(avisos, [[MSG_POPUP_BLOQUEADO, "erro"]]);
  assert.match(MSG_POPUP_BLOQUEADO, /Libere os pop-ups/);
  assert.deepEqual(log.assign, []);
});

test("avisoPopupBloqueado: aberta não avisa", () => {
  ambiente();
  const avisos = [];
  abrirNovaAba("/x", { seBloqueada: avisoPopupBloqueado((m) => avisos.push(m)) });
  assert.deepEqual(avisos, []);
});
