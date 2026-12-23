import assert from "node:assert/strict";
import test from "node:test";
import { consumirRetornoOAuth, guardarRetornoOAuth } from "../src/lib/retorno-oauth.ts";
import { marcarSessaoRecusada, mostrarAvisoDeSessao, recusaDaSessao, sessaoRecusada } from "../src/lib/offline/sessao-recusada.ts";

test("só o 401 e o 403 com o campo aberto contam como sessão encerrada", () => {
  for (const s of [401, 403]) assert.equal(recusaDaSessao(s, true), true);
  for (const s of [200, 400, 408, 429, 500, 502, 503, 504]) assert.equal(recusaDaSessao(s, true), false, `${s}`);
  assert.equal(recusaDaSessao(401, false), false);
});

test("sem sinal nada muda: o aviso só aparece com sinal", () => {
  assert.equal(mostrarAvisoDeSessao(true, true), true);
  assert.equal(mostrarAvisoDeSessao(true, false), false);
  assert.equal(mostrarAvisoDeSessao(false, true), false);
});

test("a marca vale até alguém entrar de novo", () => {
  assert.equal(sessaoRecusada(), false);
  marcarSessaoRecusada(true);
  assert.equal(sessaoRecusada(), true);
  marcarSessaoRecusada(false);
  assert.equal(sessaoRecusada(), false);
});

test("o retorno do login aceita só telas do campo, além da autorização", () => {
  const m = new Map();
  Object.defineProperty(globalThis, "sessionStorage", { configurable: true, value: { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => m.set(k, v), removeItem: (k) => m.delete(k) } });
  try {
    for (const bom of ["/campo", "/campo/pedido", "/campo/prospeccao/01a2-b3"]) {
      guardarRetornoOAuth(bom);
      assert.equal(consumirRetornoOAuth(), bom);
    }
    for (const ruim of ["/campox", "//campo.site", "/campo//x", "/campo/../login", "/campo?x=https://fora.test"]) {
      guardarRetornoOAuth(ruim);
      assert.equal(consumirRetornoOAuth(), null, ruim);
    }
  } finally {
    delete globalThis.sessionStorage;
  }
});
