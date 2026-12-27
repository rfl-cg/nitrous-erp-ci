import assert from "node:assert/strict";
import test, { after } from "node:test";
import { carregar, cota, instalarIndexedDB } from "./offline-ambiente.mjs";

// O rascunho da execução no ponto de venda (`pages/campo/exec-local.ts`): depois de concluída ele não volta, nem por uma gravação atrasada,
// nem num aparelho que já o tinha de volta; sem conseguir guardar na fila, ele continua lá. IndexedDB em memória; o código é o de produção.
const idb = instalarIndexedDB();
after(() => {
  cota.cheia = false;
  idb.desinstalar();
});
const { enfileirarExecucao, gravarRascunho, lerRascunho, novaFoto, novoRascunho } = await carregar("pages/campo/exec-local.ts");
const { filaCampo } = await carregar("lib/offline/fila.ts");
const { meta } = await carregar("lib/offline/armazem.ts");

const dono = { user_id: "u1", loja_id: "l1" };
const campanha = { id: "camp1", itens: [] };
const comFoto = (cliente) => ({ ...novoRascunho(campanha.id, { id: cliente, nome: "Mercearia" }), fotos: [novaFoto("data:image/jpeg;base64,AAAA")] });
const ler = (cliente) => lerRascunho(dono, cliente, campanha.id);
// escreve direto, como fazia a tela antes da correção
const reviver = (r) => meta(`exec:${r.cliente_id}:${r.campanha_id}`, dono).gravar(r);

test("concluída: o rascunho some e uma gravação atrasada não o traz de volta", async () => {
  const r = comFoto("c1");
  await gravarRascunho(dono, r);
  const emVoo = gravarRascunho(dono, { ...r, nota: "ainda gravando" }); // pedida antes de concluir, sem esperar
  await enfileirarExecucao(dono, campanha, r, "concluida");
  await emVoo;
  assert.equal(await ler("c1"), undefined);
  await gravarRascunho(dono, r); // pedida depois
  assert.equal(await ler("c1"), undefined);
  const outra = comFoto("c1");
  await gravarRascunho(dono, outra);
  assert.equal((await ler("c1")).id, outra.id, "a visita seguinte guarda o rascunho dela");
});

test("sem espaço para a fila: o rascunho continua e segue sendo gravado", async () => {
  const r = comFoto("c2");
  await gravarRascunho(dono, r);
  cota.cheia = true;
  await assert.rejects(enfileirarExecucao(dono, campanha, r, "concluida"));
  cota.cheia = false;
  assert.equal((await ler("c2")).id, r.id);
  await gravarRascunho(dono, { ...r, nota: "depois da falha" });
  assert.equal((await ler("c2")).nota, "depois da falha");
});

test("rascunho que já tinha voltado: some se a conclusão com as fotos está na fila", async () => {
  const r = comFoto("c3");
  await enfileirarExecucao(dono, campanha, r, "concluida");
  await meta("exec-concluida:c3:camp1", dono).apagar(); // o aparelho concluiu com a versão antiga: não há o registro
  await reviver(r);
  assert.equal(await ler("c3"), undefined);
});

test("não some o que não foi concluído: rascunho salvo, ou com foto que não entrou na fila", async () => {
  const salvo = comFoto("c4");
  const guardado = await enfileirarExecucao(dono, campanha, salvo, "rascunho");
  assert.equal((await ler("c4")).id, guardado.id);
  const r = comFoto("c5");
  await enfileirarExecucao(dono, campanha, r, "concluida");
  await meta("exec-concluida:c5:camp1", dono).apagar();
  await reviver({ ...r, fotos: [...r.fotos, novaFoto("data:image/jpeg;base64,BBBB")] });
  assert.equal((await ler("c5")).id, r.id);
  assert.ok((await filaCampo(dono).listar()).length > 0);
});
