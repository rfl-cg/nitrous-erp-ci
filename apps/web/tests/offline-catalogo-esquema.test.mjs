import assert from "node:assert/strict";
import test, { after } from "node:test";
import { carregar, instalarIndexedDB } from "./offline-ambiente.mjs";

// UX-57: o aparelho com o catálogo guardado num formato antigo (sem `esquema`, antes do `sem_saldo_ok`) baixa tudo na próxima sincronia, em vez de
// esperar cada item mudar no delta. Sobre o IndexedDB mínimo na memória (offline-ambiente.mjs); o código de produção é o de verdade.
const idb = instalarIndexedDB();
const C = await carregar("lib/offline/catalogo.ts");
after(() => idb.desinstalar());

const e = { user_id: "u-ux57", loja_id: "l-1" };
const item = (id, extra = {}) => ({ id, nome: id, codigo: id, codigo_barras: "", grupo_id: null, grupo_nome: "", estoque: "0", unidade: "un", precos: [], variacoes: [], tipo: "produto", ...extra });
const resp = (items, extra = {}) => ({ items, total: items.length, page: 1, per_page: 500, loja_id: "l-1", visao_completa: true, grupos: [], removidos: [], sincronizado_em: "2026-12-01T08:00:00Z", versao: 1, reiniciar: false, ate: "2026-12-01T08:00:05Z", proximo: "", ...extra });

test("cache sem `esquema` (de antes do sem_saldo_ok): a próxima sincronia ignora o `desde` e substitui tudo; a seguinte já é delta", async () => {
  // o aparelho de antes: item sem o campo e o ponto de partida gravado sem `esquema`
  await C.itensLocais(e).gravar("velho", item("velho"));
  await C.metaCatalogo(e).gravar({ sincronizado_em: "2026-11-01T00:00:00Z", baixado_em: "2026-11-01T00:00:00Z", visao_completa: true, versao: 1 });

  const chamadas = [];
  const servidor = async (q) => (chamadas.push({ desde: q.desde ?? null, versao: q.versao ?? null }), resp([item("novo", { sem_saldo_ok: true })]));
  const r1 = await C.sincronizarCatalogo(e, servidor);
  assert.deepEqual(chamadas, [{ desde: null, versao: null }], "sem `desde` nem versão: o servidor manda o catálogo inteiro");
  assert.equal(r1.completo, true);
  assert.deepEqual((await C.itensLocais(e).listar()).map((i) => i.id), ["novo"], "o item velho sai: o cache é substituído, não somado");
  assert.equal((await C.metaCatalogo(e).ler()).esquema, C.ESQUEMA_CATALOGO);

  const r2 = await C.sincronizarCatalogo(e, servidor);
  assert.equal(chamadas[1].desde, "2026-12-01T08:00:00Z", "já no formato novo: delta pelo ponto de partida");
  assert.equal(r2.completo, false);
  assert.deepEqual((await C.itensLocais(e).listar()).map((i) => i.id), ["novo"]);
});

test("aparelho novo (sem meta) baixa tudo e grava o esquema", async () => {
  const outro = { user_id: "u-ux57-b", loja_id: "l-1" };
  const r = await C.sincronizarCatalogo(outro, async () => resp([item("a")]));
  assert.equal(r.completo, true);
  assert.equal((await C.metaCatalogo(outro).ler()).esquema, C.ESQUEMA_CATALOGO);
});

test("UX-58: a rodada grava o interruptor de estoque da empresa; o meta de antes (sem o campo) não força baixar tudo, e a rodada seguinte o completa", async () => {
  const dono = { user_id: "u-ux58", loja_id: "l-1" };
  // meta de antes do UX-58: já no esquema atual, sem `filtrar_estoque` (não precisa subir o ESQUEMA_CATALOGO)
  await C.itensLocais(dono).gravar("a", item("a"));
  await C.metaCatalogo(dono).gravar({ sincronizado_em: "2026-12-01T00:00:00Z", baixado_em: "2026-12-01T00:00:00Z", visao_completa: true, versao: 1, esquema: C.ESQUEMA_CATALOGO });
  const chamadas = [];
  const servidor = async (q) => (chamadas.push(q.desde ?? null), resp([], { filtrar_estoque: false }));
  const r = await C.sincronizarCatalogo(dono, servidor);
  assert.equal(chamadas[0], "2026-12-01T00:00:00Z", "delta, não recomeço do zero");
  assert.equal(r.completo, false);
  assert.equal((await C.metaCatalogo(dono).ler()).filtrar_estoque, false, "a resposta traz o interruptor em toda página e a rodada o guarda");
  assert.deepEqual((await C.itensLocais(dono).listar()).map((i) => i.id), ["a"]);

  // o gestor liga de volta: a versão sobe, a rodada recomeça e o aparelho guarda o valor novo
  await C.sincronizarCatalogo(dono, async () => resp([item("a")], { filtrar_estoque: true, versao: 2, reiniciar: true }));
  assert.equal((await C.metaCatalogo(dono).ler()).filtrar_estoque, true);
});

test("ROB-96: o cache no esquema 2 (sem o barras das variações) refaz tudo na próxima sincronia, e o item guarda o `codigo_barras` da variação", async () => {
  assert.ok(C.ESQUEMA_CATALOGO >= 3, "subiu para 3 no ROB-96 (e depois disso): o delta não reenvia a variação que não mudou");
  const dono = { user_id: "u-rob96", loja_id: "l-1" };
  const variacao = { item_id: "v1", variacao: "Azul", codigo: "A-AZ", estoque: "1", precos: [], embalagens: [] };
  // o aparelho de antes: esquema 2, a variação sem o barras
  await C.itensLocais(dono).gravar("camiseta", item("camiseta", { variacoes: [variacao] }));
  await C.metaCatalogo(dono).gravar({ sincronizado_em: "2026-12-01T00:00:00Z", baixado_em: "2026-12-01T00:00:00Z", visao_completa: true, versao: 1, esquema: 2 });
  const chamadas = [];
  const servidor = async (q) => (chamadas.push(q.desde ?? null), resp([item("camiseta", { variacoes: [{ ...variacao, codigo_barras: "7893000000771" }] })]));
  const r = await C.sincronizarCatalogo(dono, servidor);
  assert.deepEqual(chamadas, [null], "sem `desde`: o servidor manda o catálogo inteiro");
  assert.equal(r.completo, true);
  const [guardado] = await C.itensLocais(dono).listar();
  assert.equal(guardado.variacoes[0].codigo_barras, "7893000000771");
  assert.equal((await C.metaCatalogo(dono).ler()).esquema, C.ESQUEMA_CATALOGO);
  await C.sincronizarCatalogo(dono, servidor);
  assert.equal(chamadas[1], "2026-12-01T08:00:00Z", "já no esquema atual: delta");
});

test("ROB-100: o cache no esquema 3 (sem o NCM e a marca) refaz tudo na próxima sincronia, e o item guarda o `busca_extra`", async () => {
  assert.ok(C.ESQUEMA_CATALOGO >= 4, "subiu para 4 no ROB-100 (e depois disso): o delta não reenvia o item que não mudou");
  const dono = { user_id: "u-rob100", loja_id: "l-1" };
  // o aparelho de antes: esquema 3, o item sem o `busca_extra`
  await C.itensLocais(dono).gravar("cabo", item("cabo"));
  await C.metaCatalogo(dono).gravar({ sincronizado_em: "2026-12-01T00:00:00Z", baixado_em: "2026-12-01T00:00:00Z", visao_completa: true, versao: 1, esquema: 3 });
  const chamadas = [];
  const servidor = async (q) => (chamadas.push(q.desde ?? null), resp([item("cabo", { busca_extra: "73269090 Elgin" })]));
  const r = await C.sincronizarCatalogo(dono, servidor);
  assert.deepEqual(chamadas, [null], "sem `desde`: o servidor manda o catálogo inteiro");
  assert.equal(r.completo, true);
  const [guardado] = await C.itensLocais(dono).listar();
  assert.equal(guardado.busca_extra, "73269090 Elgin");
  assert.equal((await C.metaCatalogo(dono).ler()).esquema, C.ESQUEMA_CATALOGO);
  await C.sincronizarCatalogo(dono, servidor);
  assert.equal(chamadas[1], "2026-12-01T08:00:00Z", "já no esquema atual: delta");
});

test("CAMPO-01: o cache no esquema 5 refaz o catálogo, sem perder o pedido em rascunho nem a fila", async () => {
  const A = await carregar("lib/offline/armazem.ts");
  const dono = { user_id: "u-campo01", loja_id: "l-1" };
  await C.itensLocais(dono).gravar("velho", item("velho"));
  await C.metaCatalogo(dono).gravar({ sincronizado_em: "2026-12-01T00:00:00Z", baixado_em: "2026-12-01T00:00:00Z", visao_completa: false, versao: 1, esquema: 5 });
  assert.equal(await A.gravarLocal("campo:rascunho", { estado: "pronto", itens: [{ item_id: "velho" }] }), true);
  assert.equal(await A.colecao("fila", dono).gravar("p1", { tipo: "pedido", estado: "pendente" }), true);
  const chamadas = [];
  const r = await C.sincronizarCatalogo(dono, async (q) => (chamadas.push(q.desde ?? null), resp([item("novo")], { visao_completa: false })));
  assert.deepEqual(chamadas, [null], "sem `desde`: o servidor manda o catálogo inteiro");
  assert.equal(r.completo, true);
  assert.deepEqual(await A.lerLocal("campo:rascunho"), { estado: "pronto", itens: [{ item_id: "velho" }] });
  assert.deepEqual(await A.colecao("fila", dono).listar(), [{ tipo: "pedido", estado: "pendente" }]);
});
