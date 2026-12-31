import assert from "node:assert/strict";
import test, { after } from "node:test";
import { carregar, cota, instalarIndexedDB } from "./offline-ambiente.mjs";

// TEST-89: a fila de envio do Modo vendedor (o que a pessoa fez sem sinal e sobe depois). Errar aqui é pedido que some ou que duplica.
// Roda sobre um IndexedDB mínimo na memória (offline-ambiente.mjs); o código de produção é o de verdade, sem mudança.

const idb = instalarIndexedDB();
const { atrasoDaTentativa, filaCampo, ATRASO_BASE_MS, ATRASO_MAX_MS } = await carregar("lib/offline/fila.ts");
const { apagarDadosDoAparelho, reabrirAparelho } = await carregar("lib/offline/armazem.ts");
const { marcarOk } = await carregar("lib/offline/rede.ts");
const { descarteDoCheckin } = await carregar("pages/campo/fila-campo-regras.ts");
after(() => {
  marcarOk(); // desliga a sonda de 10 s que a falha de rede agenda
  idb.desinstalar();
});

let n = 0;
/** Um dono novo por teste: a fila é por «usuário:loja», então os testes não se enxergam. */
const dono = () => ({ user_id: `u-${++n}`, loja_id: `l-${n}` });
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;
const novo = (caminho, extra = {}) => ({ tipo: "pedido", metodo: "POST", caminho, corpo: { caminho }, ...extra });
const AGORA = 1_000_000;
const agora = () => AGORA;
/** Enviador de mentira: devolve a resposta combinada por caminho e anota a ordem das chamadas. */
function enviador(respostas = {}) {
  const chamadas = [];
  const enviar = async (item) => {
    chamadas.push(item.caminho);
    const r = respostas[item.caminho];
    return typeof r === "function" ? r(item) : (r ?? { ok: true });
  };
  return { enviar, chamadas };
}

test("atrasoDaTentativa: 2 s, 4 s, 8 s… com teto de 5 min", () => {
  const meio = () => 0.5; // 0,8 + 0,4 · 0,5 = 1: sem variação
  assert.equal(ATRASO_BASE_MS, 2_000);
  assert.equal(ATRASO_MAX_MS, 300_000);
  assert.deepEqual([1, 2, 3, 4, 5].map((t) => atrasoDaTentativa(t, meio)), [2_000, 4_000, 8_000, 16_000, 32_000]);
  assert.equal(atrasoDaTentativa(0, meio), 2_000, "zero tentativa não encolhe abaixo da base");
  assert.equal(atrasoDaTentativa(8, meio), 256_000);
  assert.equal(atrasoDaTentativa(9, meio), 300_000, "chega no teto");
  assert.equal(atrasoDaTentativa(50, meio), 300_000, "e fica nele (sem estouro)");
});

test("atrasoDaTentativa: o aleatório dá ±20% (0 → −20%, 1 → +20%)", () => {
  assert.equal(atrasoDaTentativa(1, () => 0), 1_600);
  assert.equal(atrasoDaTentativa(1, () => 1), 2_400);
  assert.equal(atrasoDaTentativa(3, () => 0), 6_400);
  assert.equal(atrasoDaTentativa(3, () => 1), 9_600);
  assert.equal(atrasoDaTentativa(20, () => 0), 240_000, "o ±20% vale também no teto");
  assert.equal(atrasoDaTentativa(20, () => 1), 360_000);
  const padrao = atrasoDaTentativa(2);
  assert.ok(padrao >= 3_200 && padrao <= 4_800, "sem injeção usa Math.random e fica na faixa");
});

test("enfileirar: chave de idempotência UUID e seq crescente, mesmo na mesma milésima de segundo", async (t) => {
  const f = filaCampo(dono());
  t.mock.method(Date, "now", () => 4_000_000_000_000); // relógio parado: três itens no mesmo ms
  const a = await f.enfileirar(novo("/a"));
  const b = await f.enfileirar(novo("/b"));
  const c = await f.enfileirar(novo("/c"));
  assert.match(a.idempotency_key, UUID);
  assert.equal(new Set([a, b, c].map((i) => i.idempotency_key)).size, 3, "cada item tem a sua chave");
  assert.ok(a.seq < b.seq && b.seq < c.seq, `seq estritamente crescente: ${a.seq} ${b.seq} ${c.seq}`);
  assert.deepEqual((await f.listar()).map((i) => i.caminho), ["/a", "/b", "/c"], "a lista sai na ordem de entrada");
  assert.deepEqual({ estado: a.estado, tentativas: a.tentativas, proxima_em: a.proxima_em }, { estado: "pendente", tentativas: 0, proxima_em: 0 });
  assert.equal(await f.pendentes(), 3);
  const chave = "11111111-2222-4333-8444-555555555555";
  const d = await f.enfileirar(novo("/d", { idempotency_key: chave }));
  assert.equal(d.idempotency_key, chave, "a chave dada pela tela é respeitada (reenvio do mesmo pedido)");
});

test("processar: sobe em ordem, apaga o que subiu e a mesma chave vai em toda tentativa", async () => {
  const f = filaCampo(dono());
  const a = await f.enfileirar(novo("/a"));
  await f.enfileirar(novo("/b"));
  const { enviar, chamadas } = enviador();
  const r = await f.processar(enviar, agora);
  assert.deepEqual(r, { enviados: 2, parou: null, revisao: 0 });
  assert.deepEqual(chamadas, ["/a", "/b"]);
  assert.deepEqual(await f.listar(), []);
  assert.equal(await f.proximaTentativa(), null, "fila vazia: nada a agendar");
  assert.match(a.idempotency_key, UUID);
});

test("processar: PARA na primeira falha de rede; o item fica com tentativas +1 e proxima_em no futuro", async () => {
  const f = filaCampo(dono());
  await f.enfileirar(novo("/a"));
  const b = await f.enfileirar(novo("/b"));
  await f.enfileirar(novo("/c"));
  const { enviar, chamadas } = enviador({ "/b": { ok: false, rede: true } });
  const r = await f.processar(enviar, agora);
  assert.deepEqual(r, { enviados: 1, parou: "rede", revisao: 0 });
  assert.deepEqual(chamadas, ["/a", "/b"], "o /c nem é tentado: a ordem não pode inverter");
  const fica = await f.listar();
  assert.deepEqual(fica.map((i) => i.caminho), ["/b", "/c"]);
  assert.equal(fica[0].estado, "pendente");
  assert.equal(fica[0].tentativas, 1);
  assert.ok(fica[0].proxima_em >= AGORA + 1_600 && fica[0].proxima_em <= AGORA + 2_400, `recuo de 2 s ±20%: ${fica[0].proxima_em - AGORA}`);
  assert.equal(fica[0].idempotency_key, b.idempotency_key, "a chave não muda entre tentativas");
  assert.equal(fica[1].tentativas, 0);
  assert.equal(await f.proximaTentativa(), fica[0].proxima_em);
});

test("processar: o recuo cresce a cada falha de rede seguida", async () => {
  const f = filaCampo(dono());
  await f.enfileirar(novo("/a"));
  const { enviar } = enviador({ "/a": { ok: false, rede: true } });
  let t = AGORA;
  const faixas = [[1_600, 2_400], [3_200, 4_800], [6_400, 9_600]];
  for (const [i, [min, max]] of faixas.entries()) {
    const r = await f.processar(enviar, () => t);
    assert.equal(r.parou, "rede");
    const [item] = await f.listar();
    assert.equal(item.tentativas, i + 1);
    assert.ok(item.proxima_em - t >= min && item.proxima_em - t <= max, `tentativa ${i + 1}: ${item.proxima_em - t}`);
    t = item.proxima_em; // o relógio chega na hora de tentar de novo
  }
});

test("processar: item recusado (422) vai para «revisao» com o motivo, NUNCA é apagado, e a fila segue", async () => {
  const f = filaCampo(dono());
  await f.enfileirar(novo("/a"));
  const b = await f.enfileirar(novo("/b"));
  await f.enfileirar(novo("/c"));
  const { enviar, chamadas } = enviador({ "/b": { ok: false, rede: false, status: 422, mensagem: "Estoque insuficiente", dados: { existente: "x" } } });
  const r = await f.processar(enviar, agora);
  assert.deepEqual(r, { enviados: 2, parou: null, revisao: 1 });
  assert.deepEqual(chamadas, ["/a", "/b", "/c"], "o /c sobe depois da recusa do /b");
  const [item, ...resto] = await f.listar();
  assert.equal(resto.length, 0);
  assert.equal(item.id, b.id, "o recusado continua guardado");
  assert.equal(item.estado, "revisao");
  assert.equal(item.erro, "Estoque insuficiente");
  assert.deepEqual(item.dados, { existente: "x" });
  assert.equal(item.tentativas, 1);
  assert.deepEqual(item.corpo, { caminho: "/b" }, "o que a pessoa fez continua inteiro");
  assert.equal(await f.pendentes(), 0, "revisão não conta como pendente");
  // uma nova rodada não mexe nem tenta o item em revisão
  const outra = enviador();
  assert.deepEqual(await f.processar(outra.enviar, agora), { enviados: 0, parou: null, revisao: 0 });
  assert.deepEqual(outra.chamadas, []);
  assert.equal((await f.listar()).length, 1);
});

test("processar: `ok` com `recusado` apaga o item e conta como revisão, não como enviado", async () => {
  const f = filaCampo(dono());
  await f.enfileirar(novo("/a"));
  const { enviar } = enviador({ "/a": { ok: true, recusado: true } });
  assert.deepEqual(await f.processar(enviar, agora), { enviados: 0, parou: null, revisao: 1 });
  assert.deepEqual(await f.listar(), []);
});

test("processar: `espera` não conta como falha e a fila segue com o próximo", async () => {
  const f = filaCampo(dono());
  await f.enfileirar(novo("/a"));
  await f.enfileirar(novo("/b"));
  const { enviar, chamadas } = enviador({ "/a": { ok: false, espera: true } });
  const r = await f.processar(enviar, agora);
  assert.deepEqual(r, { enviados: 1, parou: null, revisao: 0 });
  assert.deepEqual(chamadas, ["/a", "/b"]);
  const [a, ...resto] = await f.listar();
  assert.equal(resto.length, 0);
  assert.deepEqual({ caminho: a.caminho, estado: a.estado, tentativas: a.tentativas, proxima_em: a.proxima_em }, { caminho: "/a", estado: "pendente", tentativas: 0, proxima_em: 0 });
});

test("processar: proxima_em no futuro devolve `espera` sem chamar o enviador", async () => {
  const f = filaCampo(dono());
  const a = await f.enfileirar(novo("/a"));
  await f.enfileirar(novo("/b"));
  await f.atualizar(a.id, { proxima_em: AGORA + 5_000 });
  const { enviar, chamadas } = enviador();
  assert.deepEqual(await f.processar(enviar, agora), { enviados: 0, parou: "espera", revisao: 0 });
  assert.deepEqual(chamadas, [], "nada é enviado, nem o /b que estava pronto: a ordem vale");
  assert.equal((await f.listar()).length, 2);
  // chegou a hora: sobe tudo
  assert.deepEqual(await f.processar(enviar, () => AGORA + 5_000), { enviados: 2, parou: null, revisao: 0 });
  assert.deepEqual(chamadas, ["/a", "/b"]);
});

test("processar: duas chamadas simultâneas do mesmo dono dividem a mesma rodada", async () => {
  const f = filaCampo(dono());
  await f.enfileirar(novo("/a"));
  await f.enfileirar(novo("/b"));
  const { enviar, chamadas } = enviador({ "/a": async () => { await new Promise((ok) => setTimeout(ok, 10)); return { ok: true }; } });
  const p1 = f.processar(enviar, agora);
  const p2 = f.processar(enviar, agora);
  assert.equal(p1, p2, "a segunda chamada devolve a promessa da primeira");
  const [r1, r2] = await Promise.all([p1, p2]);
  assert.deepEqual(r1, { enviados: 2, parou: null, revisao: 0 });
  assert.equal(r1, r2);
  assert.deepEqual(chamadas, ["/a", "/b"], "cada item foi enviado uma vez só");
  // outra instância do mesmo dono (outra tela) também divide; depois da rodada, uma nova começa limpa
  await f.enfileirar(novo("/c"));
  assert.deepEqual(await f.processar(enviar, agora), { enviados: 1, parou: null, revisao: 0 });
  assert.deepEqual(chamadas, ["/a", "/b", "/c"]);
});

test("processar: donos diferentes não dividem rodada nem fila", async () => {
  const e1 = dono();
  const e2 = dono();
  const f1 = filaCampo(e1);
  const f2 = filaCampo(e2);
  await f1.enfileirar(novo("/um"));
  await f2.enfileirar(novo("/dois"));
  const { enviar, chamadas } = enviador();
  const [r1, r2] = await Promise.all([f1.processar(enviar, agora), f2.processar(enviar, agora)]);
  assert.notEqual(r1, r2);
  assert.deepEqual([r1.enviados, r2.enviados], [1, 1]);
  assert.deepEqual(chamadas.sort(), ["/dois", "/um"]);
});

test("reenviar: zera estado, erro, dados e proxima_em; descartar apaga", async () => {
  const f = filaCampo(dono());
  const a = await f.enfileirar(novo("/a"));
  await f.enfileirar(novo("/b"));
  const { enviar } = enviador({ "/a": { ok: false, rede: false, status: 422, mensagem: "Recusado", dados: { x: 1 } } });
  await f.processar(enviar, agora);
  await f.atualizar(a.id, { proxima_em: AGORA + 9_999 });
  const antes = (await f.listar()).find((i) => i.id === a.id);
  assert.equal(antes.estado, "revisao");
  await f.reenviar(a.id);
  const depois = (await f.listar()).find((i) => i.id === a.id);
  assert.equal(depois.estado, "pendente");
  assert.equal(depois.erro, undefined);
  assert.equal(depois.dados, undefined);
  assert.equal(depois.proxima_em, 0);
  assert.equal(depois.idempotency_key, a.idempotency_key, "reenviar mantém a chave: o servidor reconhece a repetição");
  assert.equal(await f.pendentes(), 1);
  await f.reenviar("nao-existe"); // id desconhecido não cria item
  assert.equal((await f.listar()).length, 1);
  // descartar
  const c = await f.enfileirar(novo("/c"));
  await f.descartar(c.id);
  await f.descartar("nao-existe");
  assert.deepEqual((await f.listar()).map((i) => i.id), [a.id]);
});

test("avisos: aoMudarFila toca ao enfileirar, reenviar, descartar e no fim da rodada; aoEnfileirar só com item novo", async () => {
  const { aoMudarFila, aoEnfileirar } = await carregar("lib/offline/fila.ts");
  const f = filaCampo(dono());
  let mudou = 0;
  let novos = 0;
  const desligar = [aoMudarFila(() => mudou++), aoEnfileirar(() => novos++)];
  const a = await f.enfileirar(novo("/a"));
  assert.deepEqual([mudou, novos], [1, 1]);
  await f.processar(enviador({ "/a": { ok: false, rede: false, status: 422, mensagem: "x" } }).enviar, agora);
  assert.equal(novos, 1, "a rodada não conta como item novo (senão o motor entra em ciclo)");
  assert.ok(mudou >= 2);
  const m = mudou;
  await f.reenviar(a.id);
  await f.descartar(a.id);
  assert.equal(mudou, m + 2);
  assert.equal(novos, 1);
  desligar.forEach((d) => d());
});

test("aparelhoApagado interrompe a rodada: nenhum envio novo começa depois de a pessoa sair", async () => {
  const f = filaCampo(dono());
  await f.enfileirar(novo("/a"));
  await f.enfileirar(novo("/b"));
  await f.enfileirar(novo("/c"));
  // o primeiro envio está no ar quando a pessoa sai e apaga o aparelho; ele chega ao servidor, mas o /b e o /c não podem sair
  const { enviar, chamadas } = enviador({ "/a": async () => { await apagarDadosDoAparelho(); return { ok: true }; } });
  try {
    const r = await f.processar(enviar, agora);
    assert.deepEqual(chamadas, ["/a"]);
    assert.deepEqual(r, { enviados: 1, parou: null, revisao: 0 });
    assert.equal(idb.bancos.size, 0, "o banco foi apagado e a rodada não o recriou");
    assert.deepEqual(await f.listar(), [], "e nada foi regravado depois da limpeza");
  } finally {
    reabrirAparelho();
  }
  // no próximo login o aparelho volta a guardar
  await f.enfileirar(novo("/d"));
  assert.equal((await f.listar()).length, 1);
});

// ROB-90: o aparelho que não guardou NÃO pode dizer «Na fila». `enfileirar` lança `ArmazemIndisponivel`, sem avisar ninguém e sem crescer a fila.
test("ROB-90 enfileirar: com a cota estourada lança ArmazemIndisponivel, a fila não cresce e ninguém é avisado", async () => {
  const { aoMudarFila, aoEnfileirar } = await carregar("lib/offline/fila.ts");
  const { ArmazemIndisponivel } = await carregar("lib/offline/armazem.ts");
  const f = filaCampo(dono());
  const antes = await f.enfileirar(novo("/ok"));
  let avisos = 0;
  const desligar = [aoMudarFila(() => avisos++), aoEnfileirar(() => avisos++)];
  const base = avisos;
  cota.cheia = true;
  try {
    await assert.rejects(f.enfileirar(novo("/cheio")), (e) => e instanceof ArmazemIndisponivel && e.message === "Este aparelho não conseguiu salvar o pedido. Envie assim que houver conexão ou libere espaço no aparelho.");
    await assert.rejects(f.enfileirar({ tipo: "visita", metodo: "POST", caminho: "/v" }), (e) => e instanceof ArmazemIndisponivel && /salvar a visita/.test(e.message));
  } finally {
    cota.cheia = false;
    desligar.forEach((d) => d());
  }
  assert.equal(avisos, base, "nenhum ouvinte foi avisado de item que não existe");
  assert.deepEqual((await f.listar()).map((i) => i.id), [antes.id]);
  // a cota liberou: o fluxo de sempre volta
  const depois = await f.enfileirar(novo("/de-novo"));
  assert.deepEqual((await f.listar()).map((i) => i.id).sort(), [antes.id, depois.id].sort());
});

test("ROB-90 enfileirar: com o aparelho apagado (sem armazém) também lança e nada é gravado", async () => {
  const { ArmazemIndisponivel } = await carregar("lib/offline/armazem.ts");
  const f = filaCampo(dono());
  await apagarDadosDoAparelho();
  try {
    await assert.rejects(f.enfileirar(novo("/a")), ArmazemIndisponivel);
    assert.deepEqual(await f.listar(), []);
  } finally {
    reabrirAparelho();
  }
  await f.enfileirar(novo("/b"));
  assert.equal((await f.listar()).length, 1);
});

test("ROB-90 msgErro: o texto do ArmazemIndisponivel chega à pessoa; vale também sem sinal", async () => {
  const { ArmazemIndisponivel } = await carregar("lib/offline/armazem.ts");
  const { msgErro, msgErroSimples } = await carregar("lib/erro.ts");
  const e = new ArmazemIndisponivel("a leitura");
  assert.equal(msgErro(e, "padrão"), e.message);
  assert.equal(msgErroSimples(e, "padrão"), e.message);
  // sem sinal é justamente quando isto acontece: o texto do aparelho vem antes do «Sem conexão…» (no Node `navigator.onLine` é indefinido, ou seja, «sem sinal»)
  assert.equal(msgErro(e), e.message);
});

// ---- descartar ou corrigir com a rodada em curso (revisão do campocanais-57) ----------------------------------------------------------

/** Uma resposta que só chega quando o teste mandar (o envio «no ar»). */
function presa() {
  let soltar;
  const chegou = new Promise((ok) => (soltar = ok));
  return { chegou, soltar };
}
const ateChamar = async (chamadas, n) => {
  for (let i = 0; i < 200 && chamadas.length < n; i++) await new Promise((r) => setTimeout(r, 1));
  assert.equal(chamadas.length, n, "o envio não começou");
};

test("descartado durante a rodada, com o check-out na fila: o que saiu não é mandado; o corrigido sobe como está agora", async () => {
  const f = filaCampo(dono());
  await f.enfileirar(novo("/cliente", { tipo: "cliente" }));
  const saida = await f.enfileirar(novo("/checkout", { tipo: "checkout" }));
  const corrigido = await f.enfileirar(novo("/execucao", { tipo: "execucao" }));
  const corpos = [];
  const enviar = async (item) => {
    corpos.push([item.caminho, item.corpo]);
    if (item.caminho === "/cliente") {
      await f.descartar(saida.id);
      await f.atualizar(corrigido.id, { corpo: { novo: true }, idempotency_key: "chave-nova" });
    }
    return { ok: true };
  };
  await f.processar(enviar, agora);
  assert.deepEqual(corpos, [["/cliente", { caminho: "/cliente" }], ["/execucao", { novo: true }]]);
  assert.deepEqual(await f.listar(), []);
});

test("descartado com o envio no ar: a falha que volta depois não o traz de volta (rede e recusa)", async () => {
  for (const resposta of [{ ok: false, rede: true }, { ok: false, rede: false, status: 422, mensagem: "não" }]) {
    const f = filaCampo(dono());
    const a = await f.enfileirar(novo("/a"));
    await f.processar(async () => { await f.descartar(a.id); return resposta; }, agora);
    assert.deepEqual(await f.listar(), []);
    marcarOk();
  }
});

test("corrigido com o envio no ar: a resposta do envio velho não apaga nem desfaz a correção", async () => {
  for (const resposta of [{ ok: true }, { ok: false, rede: true }, { ok: false, rede: false, status: 422, mensagem: "não" }]) {
    const f = filaCampo(dono());
    const a = await f.enfileirar(novo("/execucao", { tipo: "execucao" }));
    await f.processar(async () => { await f.atualizar(a.id, { corpo: { solta: true }, idempotency_key: "chave-nova" }); return resposta; }, agora);
    const [i] = await f.listar();
    assert.deepEqual([i.corpo, i.idempotency_key, i.estado, i.erro, i.tentativas], [{ solta: true }, "chave-nova", "pendente", undefined, 0]);
    marcarOk();
  }
});

test("duas abas: o que uma descarta com a outra enviando não volta, nem o seguinte é mandado", async () => {
  const d = dono();
  const aba1 = filaCampo(d);
  const { filaCampo: filaDaAba2 } = await carregar("lib/offline/fila.ts", "aba2"); // a outra aba tem a própria rodada em curso
  const aba2 = filaDaAba2(d);
  const a = await aba1.enfileirar(novo("/a"));
  const b = await aba1.enfileirar(novo("/b"));
  const resposta = presa();
  const chamadas = [];
  const rodada = aba1.processar(async (item) => { chamadas.push(item.caminho); await resposta.chegou; return { ok: false, rede: true }; }, agora);
  await ateChamar(chamadas, 1);
  await aba2.descartar(a.id);
  await aba2.descartar(b.id);
  resposta.soltar();
  await rodada;
  assert.deepEqual(chamadas, ["/a"]);
  assert.deepEqual(await aba2.listar(), []);
  await aba2.reenviar(a.id);
  assert.equal(await aba2.atualizar(a.id, { corpo: {} }), false, "o que não existe não é recriado");
  assert.deepEqual(await aba2.listar(), []);
});

test("recarregar no meio do descarte do check-in: a fila muda toda de uma vez, ou nada muda", async () => {
  const f = filaCampo(dono());
  const visita = await f.enfileirar(novo("/campo/visitas", { tipo: "visita", corpo: { id: "v1" } }));
  for (const tipo of ["checkout", "visita_ditada", "execucao", "pedido"]) await f.enfileirar(novo(`/${tipo}`, { tipo, corpo: { visita_id: tipo === "pedido" ? undefined : "v1" } }));
  const antes = await f.listar();
  const mudar = (itens) => descarteDoCheckin(itens, visita, () => "chave-solta");
  cota.cheia = true; // a transação não se confirma (como a aba que fecha no meio)
  try {
    assert.equal(await f.transformar(mudar), false);
  } finally {
    cota.cheia = false;
  }
  assert.deepEqual(await f.listar(), antes, "nada saiu nem mudou");
  assert.equal(await f.transformar(mudar), true);
  const depois = await f.listar();
  assert.deepEqual(depois.map((i) => i.tipo), ["execucao", "pedido"]);
  assert.deepEqual([depois[0].corpo.visita_id, depois[0].idempotency_key, depois[0].estado], [undefined, "chave-solta", "pendente"]);
});

test("trava do pedido: descartado ou corrigido já não está na fila, e o que a rodada largou não conta como enviado", async () => {
  const f = filaCampo(dono());
  const a = await f.enfileirar(novo("/a"));
  const b = await f.enfileirar(novo("/b"));
  assert.equal(await f.aindaNaFila(a), true);
  await f.atualizar(a.id, { corpo: { novo: true }, idempotency_key: "outra" });
  assert.equal(await f.aindaNaFila(a), false, "corrigido");
  await f.descartar(b.id);
  assert.equal(await f.aindaNaFila(b), false, "descartado");
  const r = await f.processar(async () => ({ ok: true, largado: true }));
  assert.deepEqual([r.enviados, r.revisao], [0, 0]);
});

test("TROCA-LOJA-63: o enviador recebe a loja em que o item foi feito; recusa por outra loja deixa o item esperando, sem gastar tentativa", async () => {
  const e = dono();
  const f = filaCampo(e);
  await f.enfileirar(novo("/da-loja"));
  const vistas = [];
  const r = await f.processar(async (item) => (vistas.push(item.loja_id), { ok: false, espera: true }), agora);
  assert.deepEqual(vistas, [e.loja_id]);
  assert.deepEqual(r, { enviados: 0, parou: null, revisao: 0 });
  const [fica] = await f.listar();
  assert.deepEqual({ estado: fica.estado, tentativas: fica.tentativas, loja: fica.loja_id }, { estado: "pendente", tentativas: 0, loja: undefined }, "a loja é do escopo, não vai gravada no item");
});
