import assert from "node:assert/strict";
import test from "node:test";

Object.defineProperty(globalThis, "navigator", { value: { onLine: true }, configurable: true });
import { ehErroDeRede } from "../src/lib/offline/rede.ts";
import { criarEsfriamento, decidirRenovacao, esperaDe, lerTokenRenovado, ServidorIndisponivel, valeTentarDeNovo } from "../src/lib/renovar-sessao.ts";

// ROB-06: servidor indisponível não encerra a sessão; 401/403 continuam encerrando.
test("decidirRenovacao: tabela de status", () => {
  for (const s of [200, 201]) assert.equal(decidirRenovacao(s), "ok");
  for (const s of [429, 502, 503, 504]) assert.equal(decidirRenovacao(s), "indisponivel", String(s));
  for (const s of [400, 401, 403, 404, 422, 500, 501, 505]) assert.equal(decidirRenovacao(s), "encerrar", String(s));
});

test("valeTentarDeNovo: sem rede no aparelho não espera; servidor que respondeu e rede que só parece de pé esperam", () => {
  assert.equal(valeTentarDeNovo(new ServidorIndisponivel(2, true), false), false);
  assert.equal(valeTentarDeNovo(new ServidorIndisponivel(2, true), true), true);
  assert.equal(valeTentarDeNovo(new ServidorIndisponivel(2, false), false), true);
  assert.equal(valeTentarDeNovo(new ServidorIndisponivel(2, false), true), true);
});

test("esperaDe: segundos, data HTTP, teto de 10 s e padrão", () => {
  assert.equal(esperaDe("1"), 1);
  assert.equal(esperaDe("0"), 0);
  assert.equal(esperaDe("120"), 10);
  assert.equal(esperaDe(null), 2);
  assert.equal(esperaDe(""), 2);
  assert.equal(esperaDe("abc"), 2);
  const agora = Date.parse("2026-12-04T12:00:00Z");
  assert.equal(esperaDe("Fri, 04 Dec 2026 12:00:04 GMT", agora), 4);
  assert.equal(esperaDe("Fri, 04 Dec 2026 11:00:00 GMT", agora), 0);
  assert.equal(esperaDe("Fri, 04 Dec 2026 13:00:00 GMT", agora), 10);
});

test("ServidorIndisponivel carrega a espera e se é falha de rede", () => {
  const e = new ServidorIndisponivel(3, true);
  assert.ok(e instanceof Error);
  assert.equal(e.esperaS, 3);
  assert.equal(e.rede, true);
  assert.match(e.message, /sess/);
  assert.equal(ehErroDeRede(e), true);
});

test("criarEsfriamento: repete o erro por 5 s, depois libera; limpar zera", () => {
  let t = 1000;
  const f = criarEsfriamento(5000, () => t);
  assert.equal(f.ativo(), null);
  const e = new ServidorIndisponivel(2, false);
  f.registrar(e);
  t = 5999;
  assert.equal(f.ativo(), e);
  t = 6000;
  assert.equal(f.ativo(), null);
  f.registrar(e);
  f.limpar();
  assert.equal(f.ativo(), null);
});

// ROB-88: o corpo do 2xx da renovação. Sem JSON ou sem token vira «servidor indisponível» (a sessão não é encerrada).
const resposta = (corpo, headers = {}) => new Response(corpo, { status: 200, headers });

test("lerTokenRenovado: 200 com access_token devolve o token", async () => {
  assert.equal(await lerTokenRenovado(resposta('{"access_token": "abc"}', { "Content-Type": "application/json" })), "abc");
});

test("lerTokenRenovado: corpo que não é um token válido lança ServidorIndisponivel (sem rede) com a espera padrão", async () => {
  for (const corpo of ["<html><body>Entre na rede do hotel</body></html>", "{}", '{"access_token": ""}', '{"access_token": 7}', "null", "[]", "", '"texto"']) {
    await assert.rejects(
      lerTokenRenovado(resposta(corpo)),
      (e) => e instanceof ServidorIndisponivel && e.rede === false && e.esperaS === 2,
      JSON.stringify(corpo),
    );
  }
});

test("lerTokenRenovado: respeita o Retry-After (limitado a 10 s)", async () => {
  await assert.rejects(lerTokenRenovado(resposta("<html>", { "Retry-After": "3" })), (e) => e instanceof ServidorIndisponivel && e.esperaS === 3);
  await assert.rejects(lerTokenRenovado(resposta("", { "Retry-After": "120" })), (e) => e instanceof ServidorIndisponivel && e.esperaS === 10);
});
