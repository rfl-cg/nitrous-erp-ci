import assert from "node:assert/strict";
import test from "node:test";
import { ApiError } from "@nitrous/api-client";

// sugestoes-63: a ordem das respostas da busca, os escolhidos recentemente por pessoa e loja, os estados do microfone e o aviso
// de «resultados semelhantes». Sem navegador: armazenamento e reconhecedor são falsos.
const guardado = new Map();
globalThis.localStorage = {
  getItem: (k) => (guardado.has(k) ? guardado.get(k) : null),
  setItem: (k, v) => guardado.set(k, String(v)),
  removeItem: (k) => guardado.delete(k),
  key: (i) => [...guardado.keys()][i] ?? null,
  get length() { return guardado.size; },
};

import { criarBuscaAtrasada } from "../src/lib/busca-atrasada.ts";
import { criarDitado, limparFala } from "../src/lib/ditado.ts";
import { apagarEscolhidos, chaveRecentes, conferirEscolhidos, esquecerEscolhido, lembrarEscolhido, lerEscolhidos, MAX_ESCOLHIDOS } from "../src/lib/recentes.ts";
import { soSemelhantes, tituloSemelhantes, trechos } from "../src/lib/trechos.ts";

const microtarefas = () => new Promise((r) => setImmediate(r));
const erroDaApi = (status) => new ApiError(status, { type: "about:blank", title: "Erro", status });

function preparar(t) {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const pedidos = [];
  const entregues = [];
  const erros = [];
  const busca = criarBuscaAtrasada({
    buscar: (q, sinal) => new Promise((ok, falha) => pedidos.push({ q, sinal, ok, falha })),
    aoResultado: (r, q) => entregues.push([q, r]),
    aoErro: (e, q) => erros.push([q, e]),
  });
  return { busca, pedidos, entregues, erros };
}

test("espera 200 ms de pausa e consulta só o último texto", (t) => {
  const { busca, pedidos } = preparar(t);
  busca.pedir("fa");
  t.mock.timers.tick(150);
  busca.pedir("far");
  t.mock.timers.tick(199);
  assert.equal(pedidos.length, 0);
  t.mock.timers.tick(1);
  assert.deepEqual(pedidos.map((p) => p.q), ["far"]);
});

test("a consulta anterior é cancelada e a resposta antiga nunca passa por cima da nova", async (t) => {
  const { busca, pedidos, entregues, erros } = preparar(t);
  busca.pedir("far");
  t.mock.timers.tick(200);
  busca.pedir("fari");
  assert.equal(pedidos[0].sinal.aborted, true);
  t.mock.timers.tick(200);
  pedidos[1].ok(["nova"]);
  await microtarefas();
  pedidos[0].ok(["antiga"]);
  await microtarefas();
  assert.deepEqual(entregues, [["fari", ["nova"]]]);
  assert.deepEqual(erros, []);
});

test("cancelar descarta o que estava em voo, inclusive a falha", async (t) => {
  const { busca, pedidos, entregues, erros } = preparar(t);
  busca.pedir("far");
  t.mock.timers.tick(200);
  busca.cancelar();
  pedidos[0].falha(new Error("abortada"));
  await microtarefas();
  assert.deepEqual([entregues, erros], [[], []]);
});

test("escolhidos recentemente: separados por pessoa e loja, só id e nome, sem repetir e no máximo cinco", () => {
  guardado.clear();
  const ana = chaveRecentes("cliente", "u1", "loja1");
  for (let i = 1; i <= MAX_ESCOLHIDOS + 2; i++) lembrarEscolhido(ana, { id: `c${i}`, nome: `Cliente ${i}`, documento: "000" });
  lembrarEscolhido(ana, { id: "c4", nome: "Cliente 4" });
  assert.deepEqual(lerEscolhidos(ana).map((r) => r.id), ["c4", "c7", "c6", "c5", "c3"]);
  assert.deepEqual(Object.keys(lerEscolhidos(ana)[0]), ["id", "nome"]);
  assert.deepEqual(lerEscolhidos(chaveRecentes("cliente", "u2", "loja1")), []);
  assert.deepEqual(lerEscolhidos(chaveRecentes("cliente", "u1", "loja2")), []);
  esquecerEscolhido(ana, "c4");
  assert.equal(lerEscolhidos(ana)[0].id, "c7");
});

test("escolhidos só aparecem depois de confirmados, com o nome de hoje; quem sumiu sai do aparelho", async () => {
  guardado.clear();
  const k = chaveRecentes("cliente", "u1", "l");
  for (const id of ["falha", "semAcesso", "sumiu", "anonimizado", "fora", "ok"]) lembrarEscolhido(k, { id, nome: `Nome antigo ${id}` });
  // o sexto já tinha saído: no máximo cinco consultas
  const pedidos = [];
  const atual = await conferirEscolhidos(k, async (escolhidos) => escolhidos.map(({ id }) => {
    pedidos.push(id);
    // `null`: certamente indisponível; `undefined`: não deu para saber
    if (id === "semAcesso") return undefined;
    return id === "ok" ? { id, nome: "Nome de hoje" } : null;
  }), new AbortController().signal, "fora");
  assert.deepEqual(atual, [{ id: "ok", nome: "Nome de hoje" }]);
  assert.deepEqual(pedidos.sort(), ["anonimizado", "ok", "semAcesso", "sumiu"]);
  // o sem acesso fica (não saber não afirma que sumiu) e o cadastro em edição («fora») não é consultado nem apagado
  assert.deepEqual(lerEscolhidos(k).map((r) => r.id), ["ok", "fora", "semAcesso"]);
});

test("confirmação de uma vez só: quem não vem na resposta sai; se a consulta falha, ninguém sai", async () => {
  guardado.clear();
  const k = chaveRecentes("cliente", "u1", "l");
  lembrarEscolhido(k, { id: "a", nome: "A" });
  lembrarEscolhido(k, { id: "b", nome: "B" });
  const pedidos = [];
  for (const status of [403, 500]) {
    assert.deepEqual(await conferirEscolhidos(k, () => Promise.reject(erroDaApi(status)), new AbortController().signal), []);
  }
  assert.deepEqual(lerEscolhidos(k).map((r) => r.id), ["b", "a"]);
  const atual = await conferirEscolhidos(k, async (rs) => {
    pedidos.push(rs.map((r) => r.id));
    return rs.map((r) => (r.id === "a" ? { id: "a", nome: "A de hoje" } : null));
  }, new AbortController().signal);
  assert.deepEqual(pedidos, [["b", "a"]]);
  assert.deepEqual(atual, [{ id: "a", nome: "A de hoje" }]);
  assert.deepEqual(lerEscolhidos(k).map((r) => r.id), ["a"]);
});

test("sem conexão ou com o servidor fora, nada aparece e nada é apagado; fechar no meio não apaga", async () => {
  guardado.clear();
  const k = chaveRecentes("cliente", "u1", "l");
  lembrarEscolhido(k, { id: "a", nome: "A" });
  lembrarEscolhido(k, { id: "b", nome: "B" });
  for (const falha of [new TypeError("Failed to fetch"), erroDaApi(503), erroDaApi(401), erroDaApi(403)]) {
    assert.deepEqual(await conferirEscolhidos(k, () => Promise.reject(falha), new AbortController().signal), []);
  }
  const fechou = new AbortController();
  fechou.abort();
  await conferirEscolhidos(k, async (escolhidos) => escolhidos.map(() => null), fechou.signal);
  assert.deepEqual(lerEscolhidos(k).map((r) => r.id), ["b", "a"]);
});

test("sair da conta apaga os escolhidos de todos e não toca no resto", () => {
  guardado.clear();
  guardado.set("outra", "fica");
  lembrarEscolhido(chaveRecentes("cliente", "u1", "l"), { id: "c", nome: "C" });
  lembrarEscolhido(chaveRecentes("produto", "u2", "l"), { id: "p", nome: "P" });
  apagarEscolhidos();
  assert.deepEqual([...guardado.keys()], ["outra"]);
});

test("valor estragado no armazenamento não quebra a lista", () => {
  guardado.clear();
  const k = chaveRecentes("cliente", "u1", "l");
  guardado.set(k, "{nao é json");
  assert.deepEqual(lerEscolhidos(k), []);
  guardado.set(k, JSON.stringify([null, { id: 1 }, { id: "ok", nome: "Ok" }]));
  assert.deepEqual(lerEscolhidos(k).map((r) => r.id), ["ok"]);
});

// ---- microfone ----

function microfone(tipo = "navegador") {
  const estados = [];
  const textos = [];
  const falhas = [];
  const feitos = [];
  const ditado = criarDitado({
    reconhecedor: () => {
      const r = { tipo, parado: false, cancelado: false, iniciar(cb) { r.cb = cb; }, parar() { r.parado = true; }, cancelar() { r.cancelado = true; } };
      feitos.push(r);
      return r;
    },
    aoEstado: (e) => estados.push(e),
    aoTexto: (t) => textos.push(t),
    aoFalhar: (m) => falhas.push(m),
  });
  return { ditado, estados, textos, falhas, feitos };
}

test("a fala entra no campo sem a pontuação do fim", () => {
  const { ditado, estados, textos, falhas, feitos } = microfone();
  ditado.iniciar();
  feitos[0].cb.aoFinal("Farinha de trigo.");
  feitos[0].cb.aoFim();
  assert.deepEqual(textos, ["Farinha de trigo"]);
  assert.deepEqual(estados, ["ouvindo", "parado"]);
  assert.deepEqual(falhas, []);
  assert.equal(limparFala("  arroz 5 kg?! "), "arroz 5 kg");
});

test("fim sem fala avisa «nada reconhecido»; permissão negada avisa uma vez só", () => {
  const calado = microfone();
  calado.ditado.iniciar();
  calado.feitos[0].cb.aoFim();
  assert.deepEqual(calado.falhas, ["sem-fala"]);
  const negado = microfone();
  negado.ditado.iniciar();
  negado.feitos[0].cb.aoErro("permissao");
  negado.feitos[0].cb.aoFim();
  assert.deepEqual(negado.falhas, ["permissao"]);
  assert.equal(negado.estados.at(-1), "parado");
});

test("cancelar ignora o que ainda chegar daquela escuta", () => {
  const { ditado, textos, falhas, feitos, estados } = microfone();
  ditado.iniciar();
  ditado.cancelar();
  feitos[0].cb.aoFinal("tarde demais");
  feitos[0].cb.aoFim();
  assert.equal(feitos[0].cancelado, true);
  assert.deepEqual([textos, falhas, estados], [[], [], ["ouvindo", "parado"]]);
});

test("parar no modo servidor mostra «enviando» até a transcrição", () => {
  const { ditado, estados, feitos } = microfone("servidor");
  ditado.iniciar();
  ditado.parar();
  assert.equal(feitos[0].parado, true);
  assert.deepEqual(estados, ["ouvindo", "enviando"]);
});

// ---- resultados semelhantes ----

test("«semelhantes» só quando nenhum item traz o texto digitado", () => {
  const itens = [{ id: "farinha-nao-conta", nome: "Farinha Especial", documento: "12.345.678/0001-90" }];
  assert.equal(soSemelhantes("farina", itens), true);
  assert.equal(soSemelhantes("FARINHA esp", itens), false);
  assert.equal(soSemelhantes("12345678", itens), false);
  assert.equal(soSemelhantes("farina", []), false);
  assert.equal(tituloSemelhantes(" farina "), "Resultados semelhantes a “farina”");
  assert.deepEqual(trechos("Café Moído", "cafe"), [{ t: "Café", achou: true }, { t: " Moído", achou: false }]);
});
