import assert from "node:assert/strict";
import test from "node:test";
import { rodarUmaVez } from "../src/lib/acao-unica.ts";

// ROB-84: o núcleo do `useAcaoUnica` (a trava de reenvio do botão «Salvar»).

function cenario() {
  const guarda = { emAndamento: false };
  const estados = [];
  return { guarda, estados, opcoes: { aoMudar: (o) => estados.push(o) } };
}
const porta = () => {
  let abre;
  const espera = new Promise((r) => { abre = r; });
  return { espera, abre };
};

test("rodarUmaVez: duas chamadas no mesmo instante rodam a ação uma vez", async () => {
  const { guarda, estados, opcoes } = cenario();
  const { espera, abre } = porta();
  let rodou = 0;
  const acao = async () => { rodou++; await espera; };
  const a = rodarUmaVez(guarda, acao, opcoes);
  const b = rodarUmaVez(guarda, acao, opcoes);
  assert.equal(await b, false);
  abre();
  assert.equal(await a, true);
  assert.equal(rodou, 1);
  assert.deepEqual(estados, [true, false]);
});

test("rodarUmaVez: a chamada depois de a primeira terminar roda", async () => {
  const { guarda, opcoes } = cenario();
  let rodou = 0;
  const acao = async () => { rodou++; };
  assert.equal(await rodarUmaVez(guarda, acao, opcoes), true);
  assert.equal(await rodarUmaVez(guarda, acao, opcoes), true);
  assert.equal(rodou, 2);
});

test("rodarUmaVez: a ação que rejeita propaga o erro e libera a guarda", async () => {
  const { guarda, estados, opcoes } = cenario();
  await assert.rejects(rodarUmaVez(guarda, async () => { throw new Error("falhou"); }, opcoes), /falhou/);
  assert.equal(guarda.emAndamento, false);
  assert.deepEqual(estados, [true, false]);
  let rodou = 0;
  assert.equal(await rodarUmaVez(guarda, async () => { rodou++; }, opcoes), true);
  assert.equal(rodou, 1);
});

test("rodarUmaVez: a ação síncrona que lança também libera", async () => {
  const { guarda, opcoes } = cenario();
  await assert.rejects(rodarUmaVez(guarda, () => { throw new Error("sincrona"); }, opcoes), /sincrona/);
  assert.equal(guarda.emAndamento, false);
});

test("rodarUmaVez: depois de desmontar o estado não é gravado, mas a guarda é liberada", async () => {
  const { guarda, estados } = cenario();
  let montado = true;
  const { espera, abre } = porta();
  const p = rodarUmaVez(guarda, () => espera, { aoMudar: (o) => estados.push(o), montado: () => montado });
  montado = false;
  abre();
  await p;
  assert.deepEqual(estados, [true]);
  assert.equal(guarda.emAndamento, false);
});
