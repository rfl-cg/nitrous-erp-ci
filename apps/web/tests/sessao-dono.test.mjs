import assert from "node:assert/strict";
import test from "node:test";
import { criarCiclo } from "../src/lib/offline/ciclo.ts";
import { aceitarToken, adotarDonoDoAparelho, definirDono, donoDoCampo, donoDoToken, esquecerSessaoDoCampo, marcarSessaoRecusada, outraPessoaEntrou, sessaoRecusada } from "../src/lib/offline/sessao-recusada.ts";
import { consumirRetornoOAuth, descartarRetornoDeOutra, guardarRetornoOAuth, haRetornoOAuth } from "../src/lib/retorno-oauth.ts";

const token = (sub) => `x.${Buffer.from(JSON.stringify({ sub, tid: "t", nome: "João" })).toString("base64url")}.y`;

test("o dono vem do token; o de outra pessoa não é aceito com o campo aberto e congela", () => {
  esquecerSessaoDoCampo();
  assert.equal(donoDoToken(token("ana")), "ana");
  assert.equal(donoDoToken("nao-e-jwt"), undefined);
  assert.equal(aceitarToken(token("ana"), true), true);
  assert.equal(donoDoCampo(), "ana");
  assert.equal(aceitarToken(token("bruno"), true), false);
  assert.deepEqual([sessaoRecusada(), outraPessoaEntrou(), donoDoCampo()], [true, true, "ana"]);
  esquecerSessaoDoCampo();
  assert.deepEqual([sessaoRecusada(), outraPessoaEntrou(), donoDoCampo()], [false, false, undefined]);
});

test("aberto sem sinal, o dono é o dos dados do aparelho; fora do campo a troca segue como antes", () => {
  esquecerSessaoDoCampo();
  definirDono("ana");
  assert.equal(aceitarToken(token("bruno"), false), true);
  assert.equal(donoDoCampo(), "bruno");
  esquecerSessaoDoCampo();
});

test("outra aba gravou outra pessoa no aparelho: o dono desta não troca e o token dela segue recusado", () => {
  esquecerSessaoDoCampo();
  assert.equal(adotarDonoDoAparelho("ana"), true); // aberto sem sinal
  assert.equal(adotarDonoDoAparelho("bruno"), false); // outra aba entrou e gravou o «quem sou eu» dela
  assert.equal(adotarDonoDoAparelho(undefined), true);
  assert.equal(donoDoCampo(), "ana");
  assert.equal(aceitarToken(token("bruno"), true), false);
  assert.equal(outraPessoaEntrou(), true);
  esquecerSessaoDoCampo();
});

test("a volta ao campo é de quem teve a sessão encerrada", () => {
  const m = new Map();
  Object.defineProperty(globalThis, "sessionStorage", { configurable: true, value: { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => m.set(k, v), removeItem: (k) => m.delete(k) } });
  try {
    guardarRetornoOAuth("/campo/pedido", "ana");
    assert.equal(haRetornoOAuth(), false); // a volta ao campo não é uma autorização de aplicativo
    descartarRetornoDeOutra("ana");
    assert.equal(consumirRetornoOAuth(), "/campo/pedido");
    guardarRetornoOAuth("/campo/pedido", "ana");
    descartarRetornoDeOutra("bruno");
    assert.equal(consumirRetornoOAuth(), null);
    guardarRetornoOAuth("/oauth/autorizar?x=1");
    descartarRetornoDeOutra("bruno");
    assert.equal(haRetornoOAuth(), true);
  } finally {
    delete globalThis.sessionStorage;
  }
});

// o caso do achado: um item que já falhou uma vez tem `proxima_em` no passado; com a fila parada o ciclo agendava de segundo em segundo
test("com a sessão recusada o motor para de todo: nem aprende, nem sobe, nem agenda", async (t) => {
  t.mock.timers.enable({ apis: ["setTimeout", "Date"], now: 1_000_000 });
  esquecerSessaoDoCampo();
  const feito = { aprender: 0, processar: 0, proxima: 0 };
  const ciclo = criarCiclo({
    parado: sessaoRecusada,
    online: () => true,
    aprender: async () => void feito.aprender++,
    processar: async () => {
      feito.processar++;
      if (feito.processar === 2) marcarSessaoRecusada(true); // a renovação desta rodada foi recusada
    },
    proxima: async () => (feito.proxima++, 500),
    aCadaMs: 300_000,
  });
  const passar = async () => {
    for (let i = 0; i < 20; i++) await Promise.resolve();
  };
  await ciclo.rodar();
  assert.deepEqual(feito, { aprender: 1, processar: 1, proxima: 1 });
  t.mock.timers.tick(1_000);
  await passar();
  assert.deepEqual(feito, { aprender: 2, processar: 2, proxima: 1 });
  t.mock.timers.tick(600_000);
  ciclo.novo();
  await ciclo.rodar();
  await passar();
  assert.deepEqual(feito, { aprender: 2, processar: 2, proxima: 1 });
  ciclo.parar();
  esquecerSessaoDoCampo();
});
