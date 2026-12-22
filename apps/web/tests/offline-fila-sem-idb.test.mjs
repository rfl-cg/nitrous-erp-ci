import assert from "node:assert/strict";
import test from "node:test";
import { carregar } from "./offline-ambiente.mjs";

// ROB-90: a fila do Modo vendedor num aparelho SEM IndexedDB (janela privada antiga, bloqueio do navegador). Este arquivo nunca instala o
// IndexedDB falso (o armazém guarda o «não deu» do primeiro `abrir`, por isso é um processo à parte do `offline-fila.test.mjs`).
assert.equal(typeof indexedDB, "undefined", "o Node não tem IndexedDB");
const { filaCampo, aoMudarFila, aoEnfileirar } = await carregar("lib/offline/fila.ts");
const { ArmazemIndisponivel, aparelhoSemArmazem, gravarLocal, apagarLocal } = await carregar("lib/offline/armazem.ts");
const e = { user_id: "u-1", loja_id: "l-1" };

test("aparelhoSemArmazem: sem IndexedDB o aparelho não guarda dados", async () => {
  assert.equal(await aparelhoSemArmazem(), true);
});

test("gravarLocal e apagarLocal devolvem false sem IndexedDB", async () => {
  assert.equal(await gravarLocal("k", { a: 1 }), false);
  assert.equal(await apagarLocal("k"), false);
});

test("enfileirar lança ArmazemIndisponivel para cada tipo, sem avisar ouvinte e sem item na fila", async () => {
  const f = filaCampo(e);
  let avisos = 0;
  const desligar = [aoMudarFila(() => avisos++), aoEnfileirar(() => avisos++)];
  const frases = { pedido: "o pedido", cliente: "o cadastro do cliente", visita: "a visita", contagem: "a leitura", prospeccao: "a prospecção", entrega: "a entrega" };
  for (const [tipo, frase] of Object.entries(frases)) {
    await assert.rejects(f.enfileirar({ tipo, metodo: "POST", caminho: `/${tipo}` }), (x) => x instanceof ArmazemIndisponivel && x.message.startsWith(`Este aparelho não conseguiu guardar ${frase}.`));
  }
  desligar.forEach((d) => d());
  assert.equal(avisos, 0);
  assert.deepEqual(await f.listar(), []);
  assert.equal(await f.pendentes(), 0);
});
