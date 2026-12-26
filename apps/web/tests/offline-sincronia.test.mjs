import assert from "node:assert/strict";
import test, { after } from "node:test";
import { carregar, cota, instalarIndexedDB } from "./offline-ambiente.mjs";

// TEST-92: a sincronização do catálogo e dos clientes do aparelho (Modo vendedor). Errar aqui é produto ou cliente que some da tela
// sem ninguém ver: o cursor, o `reiniciar`, a troca de visão, os `removidos` e o ponto de partida (`sincronizado_em`) decidem o que sobra.
// O servidor é uma função (`buscar`), sem rede; o armazém é o IndexedDB mínimo da memória (offline-ambiente.mjs); o código é o de produção.

// O Node tem `navigator` mas não `onLine`; o navegador tem. Sem isto toda falha pareceria «sem rede».
Object.defineProperty(globalThis.navigator, "onLine", { configurable: true, get: () => true });
const idb = instalarIndexedDB();
const cat = await carregar("lib/offline/catalogo.ts");
const cli = await carregar("lib/offline/clientes.ts");
const { lerRede, marcarOk, msgFalhaAtualizar } = await carregar("lib/offline/rede.ts");
const { ApiError } = await import("@nitrous/api-client"); // a mesma cópia que o `rede.ts` usa (o gancho de resolução já está ligado)
after(() => {
  marcarOk(); // desliga a sonda de 10 s que a falha de rede agenda
  idb.desinstalar();
});

let n = 0;
/** Um dono novo por teste: o armazém e as rodadas em curso são por «usuário:loja», então os testes não se enxergam. */
const dono = () => ({ user_id: `u-${++n}`, loja_id: `l-${n}` });
const T0 = "2026-11-20T08:00:00Z"; // o `sincronizado_em` da primeira rodada
const T1 = "2026-11-20T09:00:00Z"; // o da segunda
const CORTE = "2026-11-20T08:00:05Z";
const ids = async (colecao) => (await colecao.listar()).map((i) => i.id).sort();

/** Um servidor de mentira: `respostas` é a lista (uma por chamada) ou uma função `(consulta, nº da chamada)`; `chamadas` guarda o que foi pedido. */
function servidor(respostas) {
  const chamadas = [];
  const buscar = async (q) => {
    chamadas.push({ ...q });
    return typeof respostas === "function" ? respostas(q, chamadas.length) : respostas[chamadas.length - 1];
  };
  return { buscar, chamadas };
}
/** A consulta que o catálogo faz, com todas as chaves (o `deepEqual` estrito distingue `undefined` de ausente). */
const consultaCat = (extra = {}) => ({ desde: undefined, page: 1, per_page: 500, sincronizar: true, versao: undefined, ate: undefined, apos: undefined, ...extra });

// ---- catálogo ---------------------------------------------------------------------------------------------------------------------------

const item = (id, extra = {}) => ({ id, nome: `Produto ${id}`, codigo: id, codigo_barras: "", grupo_id: "", grupo_nome: "", estoque: "1", unidade: "un", precos: [], variacoes: [], embalagens: [], tipo: "produto", ...extra });
const respCat = (items, extra = {}) => ({ items, total: items.length, page: 1, per_page: 500, loja_id: "l", visao_completa: false, grupos: [], removidos: [], sincronizado_em: T0, versao: 1, reiniciar: false, ate: CORTE, proximo: "", ...extra });

test("catálogo: duas páginas por cursor (`proximo`) até o fim; guarda tudo e o ponto de partida", async () => {
  const e = dono();
  const s = servidor([respCat([item("a"), item("b")], { proximo: "cursor-1" }), respCat([item("c")], { proximo: "" })]);
  const r = await cat.sincronizarCatalogo(e, s.buscar);
  assert.equal(s.chamadas.length, 2, "parou no `proximo` vazio");
  assert.deepEqual(s.chamadas[0], consultaCat());
  assert.deepEqual(s.chamadas[1], consultaCat({ page: 2, ate: CORTE, apos: "cursor-1" }), "a 2ª página leva o corte da 1ª e o cursor");
  assert.deepEqual({ itens: r.itens, removidos: r.removidos, completo: r.completo }, { itens: 3, removidos: 0, completo: true });
  assert.equal(r.parcial, undefined);
  assert.deepEqual(await ids(cat.itensLocais(e)), ["a", "b", "c"]);
  const m = await cat.metaCatalogo(e).ler();
  assert.deepEqual({ sincronizado_em: m.sincronizado_em, visao_completa: m.visao_completa, versao: m.versao, baixado_em: m.baixado_em }, { sincronizado_em: T0, visao_completa: false, versao: 1, baixado_em: r.baixado_em });
  assert.equal(lerRede().ultimaSync, r.baixado_em, "a hora que o vendedor vê é a da rodada");
  assert.equal(lerRede().sincronizando, false);
});

test("catálogo: a 2ª rodada é um delta (`desde` e `versao` guardados) e soma ao que já tinha", async () => {
  const e = dono();
  await cat.sincronizarCatalogo(e, servidor([respCat([item("a"), item("b")])]).buscar);
  const s = servidor([respCat([item("b", { nome: "B novo" }), item("c")], { sincronizado_em: T1 })]);
  const r = await cat.sincronizarCatalogo(e, s.buscar);
  assert.deepEqual(s.chamadas[0], consultaCat({ desde: T0, versao: 1 }));
  assert.equal(r.completo, false, "delta não substitui");
  assert.deepEqual(await ids(cat.itensLocais(e)), ["a", "b", "c"]);
  assert.equal((await cat.itensLocais(e).ler("b")).nome, "B novo", "o que mudou vale o novo");
  assert.equal((await cat.metaCatalogo(e).ler()).sincronizado_em, T1, "o próximo delta parte do ponto novo");
});

test("catálogo: parou no teto de páginas (200) → guarda o que veio, mas NÃO grava o ponto de partida", async () => {
  const e = dono();
  const antes = lerRede().ultimaSync;
  let k = 0;
  const s = servidor(() => respCat([item(`p${k++}`)], { proximo: `cursor-${k}` })); // um servidor que nunca acaba
  const r = await cat.sincronizarCatalogo(e, s.buscar);
  assert.equal(s.chamadas.length, 200);
  assert.deepEqual({ itens: r.itens, completo: r.completo, parcial: r.parcial }, { itens: 200, completo: true, parcial: true });
  assert.equal(await cat.itensLocais(e).contar(), 200, "o que veio fica");
  assert.equal(await cat.metaCatalogo(e).ler(), undefined, "sem `sincronizado_em`: a próxima rodada recomeça do zero");
  assert.equal(lerRede().ultimaSync, antes, "e não vira «sincronizado há pouco»");
  // a rodada seguinte, sem ponto de partida, não pede delta
  const s2 = servidor([respCat([item("z")])]);
  await cat.sincronizarCatalogo(e, s2.buscar);
  assert.equal(s2.chamadas[0].desde, undefined);
  assert.deepEqual(await ids(cat.itensLocais(e)), ["z"], "baixou tudo e substituiu");
});

test("catálogo: `reiniciar` (outra versão no servidor) apaga o que o aparelho tinha e põe só o que veio", async () => {
  const e = dono();
  await cat.sincronizarCatalogo(e, servidor([respCat([item("velho1"), item("velho2")])]).buscar);
  const s = servidor([respCat([item("novo1")], { reiniciar: true, versao: 2, proximo: "c1", sincronizado_em: T1 }), respCat([item("novo2")], { versao: 2 })]);
  const r = await cat.sincronizarCatalogo(e, s.buscar);
  assert.equal(s.chamadas[0].desde, T0, "a 1ª página ainda pergunta pelo delta");
  assert.equal(s.chamadas[1].desde, undefined, "e depois do `reiniciar` as seguintes pedem tudo");
  assert.equal(r.completo, true);
  assert.deepEqual(await ids(cat.itensLocais(e)), ["novo1", "novo2"]);
  const m = await cat.metaCatalogo(e).ler();
  assert.deepEqual({ sincronizado_em: m.sincronizado_em, versao: m.versao }, { sincronizado_em: T1, versao: 2 });
});

test("catálogo: mudou a `visao_completa` → baixa tudo de novo (sem `desde`, sem `versao`) e substitui", async () => {
  const e = dono();
  await cat.sincronizarCatalogo(e, servidor([respCat([item("v1"), item("v2")])]).buscar);
  assert.equal((await cat.metaCatalogo(e).ler()).visao_completa, false);
  // a pessoa passou a ver tudo: o delta (só `desde`) não traz o que ela não via antes
  const s = servidor((q) => respCat(q.desde ? [item("so-o-delta")] : [item("t1"), item("t2"), item("t3")], { visao_completa: true, sincronizado_em: T1 }));
  const r = await cat.sincronizarCatalogo(e, s.buscar);
  assert.equal(s.chamadas.length, 2);
  assert.equal(s.chamadas[0].desde, T0);
  assert.deepEqual([s.chamadas[1].desde, s.chamadas[1].versao], [undefined, undefined], "a 2ª tentativa é do zero");
  assert.equal(r.completo, true);
  assert.deepEqual(await ids(cat.itensLocais(e)), ["t1", "t2", "t3"], "sem sobra do cache velho nem do delta");
  assert.equal((await cat.metaCatalogo(e).ler()).visao_completa, true);
  // e a rodada seguinte, com a mesma visão, volta a ser delta
  const s2 = servidor([respCat([], { visao_completa: true, sincronizado_em: T1 })]);
  assert.equal((await cat.sincronizarCatalogo(e, s2.buscar)).completo, false);
});

test("catálogo: `removidos` apaga, exceto o id que voltou na lista da mesma rodada", async () => {
  const e = dono();
  await cat.sincronizarCatalogo(e, servidor([respCat([item("a"), item("b"), item("c"), item("d")])]).buscar);
  const s = servidor([respCat([item("c", { nome: "C de volta" })], { removidos: ["a", "c"], proximo: "c1", sincronizado_em: T1 }), respCat([], { removidos: ["d"] })]);
  const r = await cat.sincronizarCatalogo(e, s.buscar);
  assert.deepEqual(await ids(cat.itensLocais(e)), ["b", "c"], "a e d saíram; c voltou na lista e fica");
  assert.equal(r.removidos, 2, "conta só o que saiu de verdade (a, d)");
  assert.equal((await cat.itensLocais(e).ler("c")).nome, "C de volta");
});

test("catálogo: o custo nunca fica no aparelho (nem no disco nem na memória)", async () => {
  const e = dono();
  assert.deepEqual(cat.semCusto(item("x", { custo: "9.90" })), item("x"));
  const semC = item("y");
  assert.equal(cat.semCusto(semC), semC, "sem custo: devolve o mesmo objeto");
  await cat.sincronizarCatalogo(e, servidor([respCat([item("a", { custo: "5.00" }), item("b")])]).buscar);
  for (const i of await cat.itensLocais(e).listar()) assert.equal("custo" in i, false, `${i.id} guardado sem custo`);
  for (const i of await cat.itensEmMemoria(e)) assert.equal("custo" in i, false, `${i.id} em memória sem custo`);
});

test("catálogo: a gravação falhou (cota cheia) → não registra o ponto de partida", async () => {
  const e = dono();
  const antes = lerRede().ultimaSync;
  cota.cheia = true;
  try {
    const r = await cat.sincronizarCatalogo(e, servidor([respCat([item("a")])]).buscar);
    assert.equal(r.itens, 1, "veio, mas não coube");
  } finally {
    cota.cheia = false;
  }
  assert.equal(await cat.metaCatalogo(e).ler(), undefined, "um delta a partir dele perderia o que não foi guardado");
  assert.equal(await cat.itensLocais(e).contar(), 0);
  assert.equal(lerRede().ultimaSync, antes);
});

test("catálogo: chamadas simultâneas do mesmo dono dividem UMA rodada (um só `buscar`)", async () => {
  const e = dono();
  const a = servidor([respCat([item("a")])]);
  const b = servidor([respCat([item("outro")])]);
  const p1 = cat.sincronizarCatalogo(e, a.buscar);
  const p2 = cat.sincronizarCatalogo({ ...e }, b.buscar); // outro objeto, mesmo dono
  assert.equal(p1, p2, "a mesma promessa");
  const [r1, r2] = await Promise.all([p1, p2]);
  assert.equal(r1, r2);
  assert.equal(a.chamadas.length, 1);
  assert.equal(b.chamadas.length, 0, "o `buscar` da 2ª chamada nunca roda");
  assert.deepEqual(await ids(cat.itensLocais(e)), ["a"]);
  // outro dono não entra na rodada; e acabada a rodada, uma chamada nova começa outra
  const outro = dono();
  const c = servidor([respCat([item("c")])]);
  await cat.sincronizarCatalogo(outro, c.buscar);
  assert.equal(c.chamadas.length, 1);
  const d = servidor([respCat([])]);
  await cat.sincronizarCatalogo(e, d.buscar);
  assert.equal(d.chamadas.length, 1, "rodada nova");
});

test("catálogo: erro de rede derruba para «sem sinal» e sobe; erro da API não derruba; um sucesso volta", async () => {
  const e = dono();
  const queda = new TypeError("Failed to fetch");
  await assert.rejects(cat.sincronizarCatalogo(e, async () => { throw queda; }), (x) => x === queda);
  assert.equal(lerRede().online, false, "«sem sinal»");
  assert.equal(lerRede().sincronizando, false, "e não fica girando");
  assert.equal(await cat.metaCatalogo(e).ler(), undefined);
  // uma resposta de erro da API (o servidor respondeu) não é falta de sinal
  marcarOk();
  assert.equal(lerRede().online, true);
  const recusa = new ApiError(500, { title: "Erro interno" });
  await assert.rejects(cat.sincronizarCatalogo(e, async () => { throw recusa; }), (x) => x === recusa);
  assert.equal(lerRede().online, true, "o servidor respondeu: tem sinal");
  assert.equal(lerRede().sincronizando, false);
  // a rede volta: a rodada seguinte dá certo e o estado também
  await assert.rejects(cat.sincronizarCatalogo(e, async () => { throw queda; }));
  assert.equal(lerRede().online, false);
  await cat.sincronizarCatalogo(e, servidor([respCat([item("a")])]).buscar);
  assert.equal(lerRede().online, true, "a busca que deu certo tira do «sem sinal»");
});

// ---- clientes ---------------------------------------------------------------------------------------------------------------------------

const cliente = (id, extra = {}) => ({ id, nome: `Cliente ${id}`, documento: "", documento_formatado: "", bairro: "", cidade: "", celular: "", codigo: 1, ...extra });
const respCli = (items, extra = {}) => ({ items, total: items.length, per_page: 500, removidos: [], sincronizado_em: T0, ate: CORTE, proximo: "", ...extra });
/** A consulta que os clientes fazem: só as chaves do `base` + `per_page`, `ate` e `apos`. */
const consultaCli = (extra = {}) => ({ per_page: 500, ate: undefined, apos: undefined, ...extra });

test("clientes: duas páginas por cursor com `vendedor_id` e `desde`; guarda a carteira e o ponto de partida", async () => {
  const e = dono();
  const s = servidor([respCli([cliente("a"), cliente("b")], { proximo: "c1", total: 3 }), respCli([cliente("c")], { total: 0 })]);
  const q = await cli.sincronizarClientes(e, "func-1", s.buscar);
  assert.equal(q, 3, "devolve quantos clientes vieram");
  assert.deepEqual(s.chamadas[0], consultaCli({ desde: undefined, vendedor_id: "func-1" }));
  assert.deepEqual(s.chamadas[1], consultaCli({ desde: undefined, vendedor_id: "func-1", ate: CORTE, apos: "c1" }));
  assert.deepEqual(await ids(cli.clientesLocais(e)), ["a", "b", "c"]);
  const m = await cli.metaClientes(e).ler();
  assert.deepEqual({ sincronizado_em: m.sincronizado_em, escopo: m.escopo }, { sincronizado_em: T0, escopo: "carteira" });
  // a 2ª rodada é delta, no mesmo escopo, com os removidos (menos o que voltou)
  const s2 = servidor([respCli([cliente("b", { nome: "B novo" })], { removidos: ["a", "b", "c"], sincronizado_em: T1 })]);
  await cli.sincronizarClientes(e, "func-1", s2.buscar);
  assert.deepEqual(s2.chamadas[0], consultaCli({ desde: T0, vendedor_id: "func-1" }));
  assert.deepEqual(await ids(cli.clientesLocais(e)), ["b"], "a e c saíram; b voltou na lista e fica");
  assert.equal((await cli.clientesLocais(e).ler("b")).nome, "B novo");
  assert.equal((await cli.metaClientes(e).ler()).sincronizado_em, T1);
});

test("clientes: a 1ª rodada substitui o que o aparelho tinha; o delta não", async () => {
  const e = dono();
  await cli.clientesLocais(e).gravar("velho", cliente("velho"));
  await cli.sincronizarClientes(e, "f", servidor([respCli([cliente("a")])]).buscar);
  assert.deepEqual(await ids(cli.clientesLocais(e)), ["a"], "sem sobra de antes");
  await cli.sincronizarClientes(e, "f", servidor([respCli([cliente("b")], { sincronizado_em: T1 })]).buscar);
  assert.deepEqual(await ids(cli.clientesLocais(e)), ["a", "b"]);
});

test("clientes: parou no teto de páginas (100) → guarda o que veio, mas NÃO grava o ponto de partida", async () => {
  const e = dono();
  let k = 0;
  const s = servidor(() => respCli([cliente(`p${k++}`)], { proximo: `c${k}` }));
  assert.equal(await cli.sincronizarClientes(e, "f", s.buscar), 100);
  assert.equal(s.chamadas.length, 100);
  assert.equal(await cli.clientesLocais(e).contar(), 100);
  assert.equal(await cli.metaClientes(e).ler(), undefined, "a próxima rodada recomeça do zero");
});

test("clientes: sem funcionário guarda todos (sem `vendedor_id`); carteira vazia na 1ª vez cai para todos", async () => {
  const e = dono();
  const s = servidor([respCli([cliente("a")])]);
  await cli.sincronizarClientes(e, undefined, s.buscar);
  assert.deepEqual(s.chamadas[0], consultaCli({ desde: undefined }));
  assert.equal("vendedor_id" in s.chamadas[0], false);
  assert.equal((await cli.metaClientes(e).ler()).escopo, "todos");

  const e2 = dono();
  const s2 = servidor((q) => (q.vendedor_id ? respCli([], { total: 0 }) : respCli([cliente("x"), cliente("y")], { total: 2 })));
  assert.equal(await cli.sincronizarClientes(e2, "func-sem-carteira", s2.buscar), 2);
  assert.deepEqual(s2.chamadas.map((c) => c.vendedor_id), ["func-sem-carteira", undefined]);
  assert.equal((await cli.metaClientes(e2).ler()).escopo, "todos");
  assert.deepEqual(await ids(cli.clientesLocais(e2)), ["x", "y"]);
});

test("clientes: perdeu a carteira (sem funcionário ligado) → recomeça como «todos» e substitui", async () => {
  const e = dono();
  await cli.sincronizarClientes(e, "func-1", servidor([respCli([cliente("meu")])]).buscar);
  assert.equal((await cli.metaClientes(e).ler()).escopo, "carteira");
  const s = servidor([respCli([cliente("t1"), cliente("t2")], { sincronizado_em: T1 })]);
  await cli.sincronizarClientes(e, undefined, s.buscar);
  assert.equal(s.chamadas[0].desde, undefined, "o escopo mudou: não é delta");
  assert.equal("vendedor_id" in s.chamadas[0], false);
  assert.deepEqual(await ids(cli.clientesLocais(e)), ["t1", "t2"]);
  assert.equal((await cli.metaClientes(e).ler()).escopo, "todos");
});

test("clientes: chamadas simultâneas do mesmo dono dividem UMA rodada", async () => {
  const e = dono();
  const a = servidor([respCli([cliente("a")])]);
  const b = servidor([respCli([cliente("b")])]);
  const p1 = cli.sincronizarClientes(e, "f", a.buscar);
  const p2 = cli.sincronizarClientes({ ...e }, "f", b.buscar);
  assert.equal(p1, p2);
  assert.deepEqual(await Promise.all([p1, p2]), [1, 1]);
  assert.equal(a.chamadas.length, 1);
  assert.equal(b.chamadas.length, 0);
  assert.deepEqual(await ids(cli.clientesLocais(e)), ["a"]);
  const c = servidor([respCli([])]);
  await cli.sincronizarClientes(e, "f", c.buscar);
  assert.equal(c.chamadas.length, 1, "acabada a rodada, a chamada nova começa outra");
});

test("clientes: erro de rede derruba para «sem sinal» e sobe; erro da API não derruba", async () => {
  const e = dono();
  marcarOk();
  const queda = new TypeError("Failed to fetch");
  await assert.rejects(cli.sincronizarClientes(e, "f", async () => { throw queda; }), (x) => x === queda);
  assert.equal(lerRede().online, false);
  assert.equal(await cli.metaClientes(e).ler(), undefined);
  marcarOk();
  const recusa = new ApiError(403, { title: "Proibido" });
  await assert.rejects(cli.sincronizarClientes(e, "f", async () => { throw recusa; }), (x) => x === recusa);
  assert.equal(lerRede().online, true);
});

test("ROB-102: o aviso do «Atualizar» com a fila cheia diz «sem sinal» para queda de rede e «não foi possível» para o resto", () => {
  assert.equal(msgFalhaAtualizar(new TypeError("Failed to fetch")), "Sem sinal: usando o catálogo guardado no aparelho.");
  assert.equal(msgFalhaAtualizar(new ApiError(500, { title: "Erro interno" })), "Não foi possível atualizar o catálogo.");
  assert.equal(msgFalhaAtualizar(new Error("outra coisa")), "Não foi possível atualizar o catálogo.");
});
