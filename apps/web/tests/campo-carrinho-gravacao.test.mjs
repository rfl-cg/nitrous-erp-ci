import assert from "node:assert/strict";
import test, { after } from "node:test";
import { carregar, cota, instalarIndexedDB } from "./offline-ambiente.mjs";

// ROB-105: o pedido em andamento é regravado a cada mudança, em segundo plano. Se o aparelho não guarda (`gravarLocal` devolve false),
// o aviso `naoGuardado` liga uma vez, só desliga numa gravação que deu certo e não toca a cada chamada. IndexedDB mínimo em memória
// (offline-ambiente.mjs), com a cota que estoura como no ROB-90; o código de produção é o de verdade.
const idb = instalarIndexedDB();
after(() => {
  cota.cheia = false;
  idb.desinstalar();
});
const { criarGravadorDoRascunho } = await carregar("pages/campo/carrinho-gravacao.ts");
const { lerLocal } = await carregar("lib/offline/armazem.ts");
const { textoArmazemIndisponivel, ArmazemIndisponivel } = await carregar("lib/offline/armazem-erro.ts");

const ligar = () => {
  const avisos = [];
  return { avisos, g: criarGravadorDoRascunho((v) => avisos.push(v)) };
};

test("aparelho que guarda: grava e o aviso nunca liga", async () => {
  const { avisos, g } = ligar();
  await g.gravar("u:l", { id: "p1" });
  await g.gravar("u:l", { id: "p1", mexido: 2 });
  assert.deepEqual(avisos, []);
  assert.deepEqual(await lerLocal("u:l"), { id: "p1", mexido: 2 });
});

test("cota cheia: a falha liga o aviso uma vez; gravar com sucesso depois desliga", async () => {
  const { avisos, g } = ligar();
  cota.cheia = true;
  await g.gravar("u:l2", { id: "p2" });
  await g.gravar("u:l2", { id: "p2", n: 2 });
  await g.gravar("u:l2", { id: "p2", n: 3 });
  assert.deepEqual(avisos, [true], "avisa uma vez, não a cada gravação");
  assert.equal(await lerLocal("u:l2"), undefined, "nada ficou no aparelho");
  cota.cheia = false;
  await g.gravar("u:l2", { id: "p2", n: 4 });
  assert.deepEqual(avisos, [true, false], "gravou: o aviso desliga");
  assert.deepEqual(await lerLocal("u:l2"), { id: "p2", n: 4 });
  cota.cheia = true;
  await g.gravar("u:l2", { id: "p2", n: 5 });
  cota.cheia = false;
  assert.deepEqual(avisos, [true, false, true], "falhar de novo depois de um sucesso avisa de novo");
});

test("gravação que lança vira falha (nada lança para a tela)", async () => {
  const avisos = [];
  const g = criarGravadorDoRascunho((v) => avisos.push(v), async () => {
    throw new Error("boom");
  });
  await g.gravar("u:l3", {});
  assert.deepEqual(avisos, [true]);
});

test("a resposta de uma gravação velha não vale mais que a última", async () => {
  const avisos = [];
  let solta;
  const respostas = [new Promise((r) => (solta = r)), Promise.resolve(true)];
  const g = criarGravadorDoRascunho((v) => avisos.push(v), () => respostas.shift());
  const velha = g.gravar("u:l4", { n: 1 }); // ainda em voo
  await g.gravar("u:l4", { n: 2 }); // a última deu certo
  solta(false); // a velha chega depois, falhada
  await velha;
  assert.deepEqual(avisos, [], "a velha não liga o aviso por cima da última");
});

test("zerar (pedido descartado ou outra loja): desliga e ignora a gravação em voo", async () => {
  const avisos = [];
  let solta;
  const g = criarGravadorDoRascunho((v) => avisos.push(v), () => new Promise((r) => (solta = r)));
  const emVoo = g.gravar("u:l5", {});
  g.zerar();
  solta(false);
  await emVoo;
  assert.deepEqual(avisos, [], "nunca ligou");
  const g2 = criarGravadorDoRascunho((v) => avisos.push(v), async () => false);
  await g2.gravar("u:l5", {});
  g2.zerar();
  assert.deepEqual(avisos, [true, false]);
});

test("o texto da faixa é o do erro do armazém (um lugar só)", () => {
  assert.equal(textoArmazemIndisponivel("o pedido"), new ArmazemIndisponivel("o pedido").message);
  assert.match(textoArmazemIndisponivel(), /não conseguiu guardar o pedido/);
});
