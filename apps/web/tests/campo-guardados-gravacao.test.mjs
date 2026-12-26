import assert from "node:assert/strict";
import test, { after } from "node:test";
import { carregar, cota, instalarIndexedDB } from "./offline-ambiente.mjs";

// ROB-109: as duas gravações em segundo plano dos rascunhos guardados que jogavam fora o `false` do `gravarLocal` (aparelho sem espaço):
// o «enviando» que volta a «pronto» ao abrir a lista e a troca do cliente provisório pelo do sistema. IndexedDB mínimo em memória
// (offline-ambiente.mjs) com a cota que estoura como no ROB-90; o código de produção é o de verdade. A faixa do pedido (ROB-105) some
// no aparelho sem IndexedDB, onde o cabeçalho já avisa.
const idb = instalarIndexedDB();
after(() => {
  cota.cheia = false;
  idb.desinstalar();
});
const { voltarAPronto, religarTodos, mudarRascunho } = await carregar("pages/campo/guardados-gravacao.ts");
const { destinoNoCarregar } = await carregar("pages/campo/guardados-regras.ts");
const { faixaNaoGuardadoVisivel } = await carregar("pages/campo/carrinho-gravacao.ts");
const { lerLocal, gravarLocal } = await carregar("lib/offline/armazem.ts");
const { ArmazemIndisponivel, textoArmazemIndisponivel } = await carregar("lib/offline/armazem-erro.ts");

const AGORA = Date.parse("2026-12-10T12:00:00Z");
const rascunho = (extra = {}) => ({ id: "r1", user_id: "u1", loja_id: "l1", criado_em: "2026-12-10T10:00:00Z", mexido_em: "2026-12-10T10:00:00Z", estado: "enviando", linhas: [{ item_id: "i1" }], cliente: { id: "tmp-a", nome: "Ana", provisorio: true }, ...extra });
const trocarTmp = (r) => (r.cliente?.id === "tmp-a" ? { ...r, cliente: { id: "c-real", nome: "Ana" } } : null);

test("enviando sem envio em curso: a lista mostra «pronto» na hora; com a cota cheia o disco segue «enviando» e a próxima abertura repete a volta", async () => {
  const r = rascunho({ id: "r-volta" });
  await gravarLocal("rasc:r-volta", r);
  cota.cheia = true;
  const { volta, gravado } = voltarAPronto(r, "rasc:r-volta");
  assert.equal(volta.estado, "pronto", "a lista em memória já mostra pronto");
  assert.equal(await gravado, false, "o aparelho não gravou");
  cota.cheia = false;
  const noDisco = await lerLocal("rasc:r-volta");
  assert.equal(noDisco.estado, "enviando", "o disco não mudou");
  assert.equal(destinoNoCarregar(noDisco, AGORA, false), "voltar_a_pronto", "a próxima abertura da lista cai no mesmo caso e tenta de novo");
  const outra = voltarAPronto(noDisco, "rasc:r-volta");
  assert.equal(await outra.gravado, true, "com espaço, grava");
  assert.equal((await lerLocal("rasc:r-volta")).estado, "pronto");
});

test("voltarAPronto: gravador que lança vale como «não guardou» (nada lança para a lista)", async () => {
  const { volta, gravado } = voltarAPronto(rascunho(), "k", async () => {
    throw new Error("boom");
  });
  assert.equal(volta.estado, "pronto");
  assert.equal(await gravado, false);
});

test("religarTodos: cota cheia lança ArmazemIndisponivel, a lista em memória não muda e o disco segue com o cliente provisório", async () => {
  const r = rascunho({ id: "r-cota", estado: "pronto" });
  await gravarLocal("rasc:r-cota", r);
  const gravados = [];
  cota.cheia = true;
  await assert.rejects(
    religarTodos([r], trocarTmp, (x) => `rasc:${x.id}`, (x) => gravados.push(x)),
    (e) => e instanceof ArmazemIndisponivel && e.message === textoArmazemIndisponivel("o pedido"),
  );
  cota.cheia = false;
  assert.deepEqual(gravados, [], "a memória só recebe o que o aparelho gravou");
  assert.equal((await lerLocal("rasc:r-cota")).cliente.id, "tmp-a", "o disco guarda o cliente provisório");
});

test("religarTodos: repetir depois da falha completa a troca (idempotente) e não mexe no que já foi trocado", async () => {
  const a = rascunho({ id: "r-a", estado: "pronto" });
  const b = rascunho({ id: "r-b", estado: "pronto" });
  const outroCliente = rascunho({ id: "r-c", estado: "pronto", cliente: { id: "c-9", nome: "Beto" } });
  for (const x of [a, b, outroCliente]) await gravarLocal(`rasc:${x.id}`, x);
  const gravados = [];
  // só o rascunho «r-b» falha: o «r-a» é gravado e chega à memória, o «r-c» não é do cliente provisório
  const gravar = async (chave, valor) => (chave === "rasc:r-b" ? false : gravarLocal(chave, valor));
  await assert.rejects(religarTodos([a, b, outroCliente, null, { id: "sem-linhas" }], trocarTmp, (x) => `rasc:${x.id}`, (x) => gravados.push(x.id), gravar), ArmazemIndisponivel);
  assert.deepEqual(gravados, ["r-a"]);
  assert.equal((await lerLocal("rasc:r-a")).cliente.id, "c-real");
  assert.equal((await lerLocal("rasc:r-b")).cliente.id, "tmp-a");
  // a próxima rodada da fila lê o disco de novo: o «r-a» já foi trocado (nada a fazer), o «r-b» agora grava
  const lidos = [await lerLocal("rasc:r-a"), await lerLocal("rasc:r-b"), await lerLocal("rasc:r-c")];
  const segunda = [];
  await religarTodos(lidos, trocarTmp, (x) => `rasc:${x.id}`, (x) => segunda.push(x.id));
  assert.deepEqual(segunda, ["r-b"]);
  assert.equal((await lerLocal("rasc:r-b")).cliente.id, "c-real");
  assert.equal((await lerLocal("rasc:r-c")).cliente.id, "c-9", "o de outro cliente ficou como estava");
});

test("religarTodos: aparelho que guarda e nada a trocar não lança", async () => {
  await religarTodos([], trocarTmp, () => "k", () => assert.fail("nada a gravar"));
  await religarTodos([rascunho({ cliente: { id: "c-9", nome: "Beto" } })], trocarTmp, () => "k", () => assert.fail("não é do cliente provisório"));
});

test("faixa do pedido: só com aparelho que guarda e gravação que falhou; sem IndexedDB o cabeçalho já avisa", () => {
  assert.equal(faixaNaoGuardadoVisivel(true, false), true, "cota cheia: avisa");
  assert.equal(faixaNaoGuardadoVisivel(true, true), false, "sem IndexedDB: só o cabeçalho (campo-sem-armazem)");
  assert.equal(faixaNaoGuardadoVisivel(true, null), false, "ainda respondendo: não pisca");
  assert.equal(faixaNaoGuardadoVisivel(false, false), false);
  assert.equal(faixaNaoGuardadoVisivel(false, true), false);
  assert.equal(faixaNaoGuardadoVisivel(false, null), false);
});

test("trava do rascunho: apagado do aparelho não volta; o que só está na tela (cota cheia, sem armazém) vale pela cópia", async () => {
  const r = rascunho({ id: "r-trava", estado: "pronto" });
  const igual = (atual) => (atual?.mexido_em === r.mexido_em ? { ...atual, estado: "enviando" } : null);
  const naTela = (soNaTela) => () => ({ copia: r, soNaTela });

  await gravarLocal("rasc:r-trava", r);
  assert.equal((await mudarRascunho("rasc:r-trava", igual, naTela(false))).novo.estado, "enviando");
  assert.equal((await lerLocal("rasc:r-trava")).estado, "enviando");
  // outra aba apagou: a cópia da tela não o traz de volta
  assert.equal((await mudarRascunho("rasc:apagado", igual, naTela(false))).novo, null);
  assert.equal(await lerLocal("rasc:apagado"), undefined);
  // o aparelho nunca o gravou: vale a tela
  assert.equal((await mudarRascunho("rasc:so-na-tela", igual, naTela(true))).novo.estado, "enviando");
  // não dá para ler o aparelho
  const semArmazem = await mudarRascunho("rasc:r-trava", igual, naTela(false), async () => false);
  assert.deepEqual([semArmazem.novo.estado, semArmazem.gravou], ["enviando", false]);
});

test("trava do rascunho: marcado como só na tela, mas sem cópia (lista carregando), vale o disco", async () => {
  const r = rascunho({ id: "r-sem-copia", estado: "na_fila" });
  await gravarLocal("rasc:r-sem-copia", r);
  const feito = await mudarRascunho("rasc:r-sem-copia", (atual) => (atual?.estado === "na_fila" ? { ...atual, estado: "enviando" } : null), () => ({ copia: undefined, soNaTela: true }));
  assert.equal(feito.novo.estado, "enviando");
});

test("app fechado no meio com o aparelho cheio: o «pronto» que só a tela tem passa na trava do envio", async () => {
  const r = rascunho({ id: "r-cheio" });
  await gravarLocal("rasc:r-cheio", r);
  cota.cheia = true;
  const { volta, gravado } = voltarAPronto(r, "rasc:r-cheio");
  assert.equal(await gravado, false);
  const pronto = (atual) => (atual?.estado === "pronto" ? { ...atual, estado: "enviando" } : null);
  assert.equal((await mudarRascunho("rasc:r-cheio", pronto, () => ({ copia: volta, soNaTela: false }))).novo, null, "pelo disco, ainda «enviando»");
  assert.equal((await mudarRascunho("rasc:r-cheio", pronto, () => ({ copia: volta, soNaTela: true }))).novo.estado, "enviando");
  cota.cheia = false;
});
