import assert from "node:assert/strict";
import test from "node:test";
import { imprimirDocumento } from "../src/lib/documentos.ts";
import { avisoPopupBloqueado, MSG_POPUP_BLOQUEADO } from "../src/lib/novaAba.ts";

// UX-40: com a janela bloqueada, `imprimirDocumento` avisa pelo `seBloqueada` e não sai da tela; sem ele, o recuo antigo (location.assign) não muda.
function ambiente({ aberta }) {
  const log = { abriu: [], assign: [] };
  globalThis.document = { documentElement: { dataset: { ui: "desktop" } } };
  globalThis.window = {
    open: (...a) => (log.abriu.push(a), aberta ? { opener: "x" } : null),
    location: { assign: (u) => log.assign.push(u) },
  };
  return log;
}

test("janela bloqueada com avisoPopupBloqueado: avisa uma vez e fica na tela", () => {
  const log = ambiente({ aberta: false });
  const avisos = [];
  imprimirDocumento("/imprimir/separacao?id=1&formato=a4", undefined, avisoPopupBloqueado((m, t) => avisos.push([m, t])));
  assert.deepEqual(avisos, [[MSG_POPUP_BLOQUEADO, "erro"]]);
  assert.deepEqual(log.assign, []);
  assert.equal(log.abriu.length, 1);
});

test("janela bloqueada sem seBloqueada: continua indo para a URL (quem não passa não muda)", () => {
  const log = ambiente({ aberta: false });
  imprimirDocumento("/imprimir/danfe?modelo=nfe&ids=1");
  assert.deepEqual(log.assign, ["/imprimir/danfe?modelo=nfe&ids=1"]);
});

test("janela aberta: não avisa e chama aoFechar", () => {
  const log = ambiente({ aberta: true });
  let avisou = false;
  let fechou = false;
  imprimirDocumento("/x", () => (fechou = true), () => (avisou = true));
  assert.equal(avisou, false);
  assert.equal(fechou, true);
  assert.deepEqual(log.assign, []);
});
