import assert from "node:assert/strict";
import test from "node:test";
import { criarLojaPreferencias } from "../src/lib/preferencias-ui-loja.ts";

// RV-09: o miolo das preferências de tela, sem React e sem a API.
const espera = (ms) => new Promise((r) => setTimeout(r, ms));

function memoria(inicial = {}) {
  const m = new Map(Object.entries(inicial));
  return { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => m.set(k, String(v)), m };
}

function cenario({ servidor = {}, local = {}, quem = "ana" } = {}) {
  const chamadas = [];
  const contas = { ana: { ...servidor }, bia: {} };
  const ctx = { quem };
  const arm = memoria(local);
  const loja = criarLojaPreferencias({
    ms: 10,
    quem: () => ctx.quem,
    armazenamento: () => arm,
    transporte: {
      ler: async () => {
        chamadas.push(["ler", ctx.quem]);
        return { $schema: "x", ...contas[ctx.quem] };
      },
      gravar: async (chave, valor) => {
        chamadas.push(["gravar", ctx.quem, chave, valor]);
        contas[ctx.quem][chave] = valor;
      },
      apagar: async (chave) => {
        chamadas.push(["apagar", ctx.quem, chave]);
        delete contas[ctx.quem][chave];
      },
    },
  });
  return { loja, chamadas, contas, ctx, arm };
}

const DIREITA = { modo: "fixo", posicao: "direita" };
const EMBAIXO = { modo: "sempre_embaixo", posicao: "embaixo" };

test("pinta com o aparelho e o servidor manda depois de ler (uma vez por carga)", async () => {
  const { loja, chamadas, arm } = cenario({ servidor: { dock: EMBAIXO }, local: { "nitrous.preferencias-ui.ana": JSON.stringify({ dock: DIREITA }) } });
  assert.deepEqual(loja.obter("ana", "dock"), DIREITA);
  await loja.garantir("ana");
  await loja.garantir("ana");
  assert.deepEqual(loja.obter("ana", "dock"), EMBAIXO);
  assert.equal(chamadas.filter((c) => c[0] === "ler").length, 1);
  assert.deepEqual(JSON.parse(arm.m.get("nitrous.preferencias-ui.ana")), { dock: EMBAIXO }); // sem o $schema
});

test("várias mudanças seguidas viram uma gravação; restaurar apaga no servidor", async () => {
  const { loja, chamadas, contas } = cenario();
  let avisos = 0;
  loja.assinar(() => avisos++);
  loja.definir("ana", "dock", DIREITA);
  loja.definir("ana", "dock", EMBAIXO);
  assert.deepEqual(loja.obter("ana", "dock"), EMBAIXO); // na hora, na tela
  assert.equal(avisos, 2);
  await espera(30);
  assert.deepEqual(chamadas, [["gravar", "ana", "dock", EMBAIXO]]);
  loja.definir("ana", "dock", undefined);
  assert.equal(loja.obter("ana", "dock"), undefined);
  await espera(30);
  assert.deepEqual(chamadas.at(-1), ["apagar", "ana", "dock"]);
  assert.equal(contas.ana.dock, undefined);
});

test("a gravação pendente não vai para a conta de outra pessoa", async () => {
  const { loja, chamadas, ctx } = cenario();
  loja.definir("ana", "dock", DIREITA);
  ctx.quem = "bia"; // saiu e outra pessoa entrou antes de gravar
  await espera(30);
  assert.equal(chamadas.length, 0);
  assert.equal(loja.obter("bia", "dock"), undefined); // cada pessoa com a sua
  assert.deepEqual(loja.obter("ana", "dock"), DIREITA);
});

test("ler do servidor não desfaz uma mudança ainda pendente; descarregar grava já", async () => {
  const { loja, chamadas } = cenario({ servidor: { dock: EMBAIXO } });
  loja.definir("ana", "dock", DIREITA);
  await loja.garantir("ana");
  assert.deepEqual(loja.obter("ana", "dock"), DIREITA);
  loja.descarregar();
  await espera(0);
  assert.deepEqual(chamadas.at(-1), ["gravar", "ana", "dock", DIREITA]);
});

test("a leitura lenta do servidor não desfaz uma mudança que já foi gravada", async () => {
  let soltar;
  const chamadas = [];
  const loja = criarLojaPreferencias({
    ms: 5,
    quem: () => "ana",
    transporte: {
      ler: () => new Promise((r) => (soltar = () => r({ dock: EMBAIXO }))),
      gravar: (chave, valor) => (chamadas.push(["gravar", chave, valor]), Promise.resolve()),
      apagar: () => Promise.resolve(),
    },
  });
  const lendo = loja.garantir("ana");
  loja.definir("ana", "dock", DIREITA);
  await espera(20); // a gravação sai antes da resposta da leitura
  assert.deepEqual(chamadas.at(-1), ["gravar", "dock", DIREITA]);
  soltar();
  await lendo;
  assert.deepEqual(loja.obter("ana", "dock"), DIREITA);
});

test("sem rede e sem armazenamento: fica a memória, sem erro", async () => {
  const loja = criarLojaPreferencias({
    ms: 5,
    quem: () => "ana",
    armazenamento: () => {
      throw new Error("bloqueado");
    },
    transporte: { ler: () => Promise.reject(new Error("rede")), gravar: () => Promise.reject(new Error("rede")), apagar: () => Promise.reject(new Error("rede")) },
  });
  await loja.garantir("ana");
  loja.definir("ana", "dock", DIREITA);
  await espera(20);
  assert.deepEqual(loja.obter("ana", "dock"), DIREITA);
});
