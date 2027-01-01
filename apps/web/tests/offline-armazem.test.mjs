import assert from "node:assert/strict";
import test, { after } from "node:test";
import { bloqueio, carregar, falha, instalarIndexedDB } from "./offline-ambiente.mjs";

// TEST-89: o armazém local do Modo vendedor (IndexedDB): escopo «usuário:loja», o que conta como «não enviado» e o «apagar dados do aparelho».
// Roda sobre um IndexedDB mínimo na memória (offline-ambiente.mjs); o código de produção é o de verdade, sem mudança.

// Um aparelho SEM IndexedDB, aberto antes de instalar o falso (o armazém guarda o «não deu» do primeiro `abrir`, por isso é outra cópia do módulo).
const semIdb = await carregar("lib/offline/armazem.ts", "sem-idb");
assert.equal(typeof indexedDB, "undefined", "o Node não tem IndexedDB");
await semIdb.colecao("catalogo", { user_id: "u", loja_id: "l" }).listar(); // o primeiro `abrir` acontece agora, sem IndexedDB

const idb = instalarIndexedDB();
const A = await carregar("lib/offline/armazem.ts");
after(() => idb.desinstalar());

const { colecao, meta, metaGlobal, ehNaoEnviado, contarNaoEnviados, apagarDadosDoAparelho, reabrirAparelho, aparelhoApagado, quandoApagarDados, gravarLocal, lerLocal, apagarLocal, listarLocal, escopoDe, VERSAO_BANCO } = A;

const ana = { user_id: "u-ana", loja_id: "l-1" };
const anaOutraLoja = { user_id: "u-ana", loja_id: "l-2" };
const beto = { user_id: "u-beto", loja_id: "l-1" };

test("sem IndexedDB: listas vazias e gravações que devolvem false (nada lança)", async () => {
  const c = semIdb.colecao("catalogo", ana);
  assert.equal(await c.gravar("x", { a: 1 }), false);
  assert.deepEqual(await c.listar(), []);
  assert.equal(await c.contar(), 0);
  assert.equal(await c.ler("x"), undefined);
  assert.equal(await c.apagar("x"), false);
  assert.equal(await c.aplicar([["y", { a: 2 }]]), false);
  assert.deepEqual(await semIdb.contarNaoEnviados(), { pedidos: 0, clientes: 0 });
  assert.deepEqual(await semIdb.apagarDadosDoAparelho(), { completo: true }, "sem IndexedDB não há o que ficar"); // não lança
  semIdb.reabrirAparelho();
});

test("escopoDe: «usuário:loja» a partir do «quem sou eu»", () => {
  assert.deepEqual(escopoDe({ user_id: "u", loja_atual: { id: "l" }, outro: 1 }), { user_id: "u", loja_id: "l" });
});

test("colecao: grava, lê, lista, conta e apaga", async () => {
  assert.ok(VERSAO_BANCO >= 3);
  const c = colecao("catalogo", ana);
  assert.equal(await c.gravar("p1", { nome: "Parafuso" }), true);
  assert.equal(await c.gravar("p2", { nome: "Porca" }), true);
  assert.deepEqual(await c.ler("p1"), { nome: "Parafuso" });
  assert.equal(await c.ler("nao-existe"), undefined);
  assert.deepEqual((await c.listar()).map((x) => x.nome), ["Parafuso", "Porca"]);
  assert.equal(await c.contar(), 2);
  assert.equal(await c.gravar("p1", { nome: "Parafuso M8" }), true, "gravar de novo no mesmo id substitui");
  assert.equal((await c.ler("p1")).nome, "Parafuso M8");
  assert.equal(await c.contar(), 2);
  assert.equal(await c.apagar("p1"), true);
  assert.equal(await c.ler("p1"), undefined);
  assert.deepEqual(await c.listar(), [{ nome: "Porca" }]);
  assert.equal(await c.apagar("p1"), true, "apagar o que não existe não é erro");
});

test("colecao: dois escopos «usuário:loja» não se misturam (nem o mesmo id)", async () => {
  const dela = colecao("clientes", ana);
  const deleOutraLoja = colecao("clientes", anaOutraLoja);
  const dele = colecao("clientes", beto);
  await dela.gravar("c1", { dono: "ana-l1" });
  await deleOutraLoja.gravar("c1", { dono: "ana-l2" });
  await dele.gravar("c1", { dono: "beto-l1" });
  await dele.gravar("c2", { dono: "beto-l1" });
  assert.deepEqual(await dela.listar(), [{ dono: "ana-l1" }]);
  assert.deepEqual(await deleOutraLoja.listar(), [{ dono: "ana-l2" }]);
  assert.equal((await dele.listar()).length, 2);
  assert.equal(await dela.contar(), 1);
  assert.equal((await dele.ler("c1")).dono, "beto-l1");
  // apagar de um não toca nos outros
  await dela.apagar("c1");
  assert.deepEqual(await dela.listar(), []);
  assert.equal(await deleOutraLoja.contar(), 1);
  assert.equal(await dele.contar(), 2);
  // o mesmo nome de coleção em outra loja do banco não vaza
  assert.deepEqual(await colecao("catalogo", beto).listar(), []);
});

test("colecao: um escopo que começa igual ao outro não vaza (u:1 e u:10)", async () => {
  const curto = colecao("formas_pagamento", { user_id: "u", loja_id: "1" });
  const longo = colecao("formas_pagamento", { user_id: "u", loja_id: "10" });
  await curto.gravar("f", { v: "curto" });
  await longo.gravar("f", { v: "longo" });
  await longo.gravar("g", { v: "longo2" });
  assert.deepEqual(await curto.listar(), [{ v: "curto" }]);
  assert.equal(await longo.contar(), 2);
});

test("colecao.aplicar: várias mudanças de uma vez; `substituir` esvazia só a coleção do dono", async () => {
  const c = colecao("catalogo", beto);
  const caio = { user_id: "u-caio", loja_id: "l-1" };
  await colecao("catalogo", caio).gravar("a-fica", { v: "caio" });
  await c.aplicar([["1", { v: 1 }], ["2", { v: 2 }], ["3", { v: 3 }]]);
  assert.equal(await c.contar(), 3);
  await c.aplicar([["4", { v: 4 }]], ["1"]);
  assert.deepEqual((await c.listar()).map((x) => x.v), [2, 3, 4]);
  await c.aplicar([["9", { v: 9 }]], [], true);
  assert.deepEqual(await c.listar(), [{ v: 9 }], "substituir apaga o que havia do dono e grava o novo");
  assert.deepEqual(await colecao("catalogo", caio).listar(), [{ v: "caio" }], "o outro dono não é tocado");
});

test("meta e metaGlobal: um valor por nome, por dono; o global fica fora do escopo", async () => {
  const m = meta("catalogo", ana);
  assert.equal(await m.ler(), undefined);
  await m.gravar({ sincronizado_em: "2026-01-01" });
  assert.deepEqual(await m.ler(), { sincronizado_em: "2026-01-01" });
  assert.equal(await meta("catalogo", beto).ler(), undefined);
  assert.equal(await meta("clientes", ana).ler(), undefined);
  await m.apagar();
  assert.equal(await m.ler(), undefined);
  const g = metaGlobal("me");
  assert.equal(await g.ler(), undefined);
  assert.equal(await g.gravar({ user_id: "u-ana" }), true);
  assert.deepEqual(await g.ler(), { user_id: "u-ana" });
});

test("rascunhos: gravarLocal, lerLocal, listarLocal por prefixo e apagarLocal", async () => {
  await gravarLocal("u-ana:l-1", { linhas: [1] });
  await gravarLocal("u-ana:l-1:outro", { linhas: [2] });
  await gravarLocal("u-beto:l-1", { linhas: [3] });
  assert.deepEqual(await lerLocal("u-ana:l-1"), { linhas: [1] });
  assert.equal((await listarLocal("u-ana:")).length, 2);
  assert.equal((await listarLocal("u-beto:")).length, 1);
  assert.deepEqual(await listarLocal("ninguem:"), []);
  await apagarLocal("u-ana:l-1");
  assert.equal(await lerLocal("u-ana:l-1"), undefined);
  assert.equal((await listarLocal("u-ana:")).length, 1);
  for (const k of ["u-ana:l-1:outro", "u-beto:l-1"]) await apagarLocal(k);
});

test("ehNaoEnviado: rascunho vazio não conta; com itens conta; «enviado» não; a fila sempre conta", () => {
  assert.equal(ehNaoEnviado("rascunhos", { linhas: [{ id: 1 }], estado: "rascunho" }), true);
  assert.equal(ehNaoEnviado("rascunhos", { linhas: [{ id: 1 }] }), true, "sem estado = em andamento");
  assert.equal(ehNaoEnviado("rascunhos", { linhas: [{ id: 1 }], estado: "na_fila" }), true);
  assert.equal(ehNaoEnviado("rascunhos", { linhas: [{ id: 1 }], estado: "enviado" }), false, "o histórico já enviado não conta");
  assert.equal(ehNaoEnviado("rascunhos", { linhas: [], estado: "rascunho" }), false, "rascunho vazio não conta");
  assert.equal(ehNaoEnviado("rascunhos", { estado: "rascunho" }), false);
  assert.equal(ehNaoEnviado("rascunhos", { linhas: "x" }), false);
  assert.equal(ehNaoEnviado("rascunhos", null), false);
  assert.equal(ehNaoEnviado("rascunhos", undefined), false);
  assert.equal(ehNaoEnviado("fila", { estado: "pendente" }), true);
  assert.equal(ehNaoEnviado("fila", { estado: "revisao" }), true, "o que precisa de revisão ainda não chegou");
  assert.equal(ehNaoEnviado("fila", null), true);
});

/** Começa de um aparelho vazio, sem confundir com o que os testes anteriores gravaram. */
async function aparelhoLimpo() {
  await apagarDadosDoAparelho();
  reabrirAparelho();
}
const fila = (e, id, tipo = "pedido", estado = "pendente") => colecao("fila", e).gravar(id, { id, tipo, estado });

test("contarNaoEnviados: pedidos (rascunhos com itens, fila) e cadastros de cliente novo, de todos os donos", async () => {
  await aparelhoLimpo();
  assert.deepEqual(await contarNaoEnviados(), { pedidos: 0, clientes: 0 });
  await gravarLocal("u-ana:l-1", { linhas: [1], estado: "rascunho" });
  await gravarLocal("u-beto:l-1", { linhas: [1, 2], estado: "rascunho" });
  await gravarLocal("u-ana:l-2", { linhas: [], estado: "rascunho" });
  await gravarLocal("u-ana:l-3", { linhas: [1], estado: "enviado" });
  await fila(ana, "f1", "pedido");
  await fila(ana, "f2", "cliente");
  await fila(beto, "f3", "cliente", "revisao");
  const r = await contarNaoEnviados();
  assert.equal(r.clientes, 2, "clientes novos na fila, pendentes ou em revisão, de qualquer dono");
  assert.equal(r.pedidos, 2, "só os rascunhos com itens e ainda não enviados");
});

test("apagarDadosDoAparelho({ manterNaoEnviados: true }): mantém fila e rascunhos; apaga catálogo, clientes, formas e meta", async () => {
  await aparelhoLimpo();
  let avisos = 0;
  const desliga = quandoApagarDados(() => avisos++);
  await colecao("catalogo", ana).gravar("p", { n: 1 });
  await colecao("clientes", ana).gravar("c", { n: 1 });
  await colecao("clientes", beto).gravar("c", { n: 2 });
  await colecao("formas_pagamento", ana).gravar("f", { n: 1 });
  await meta("catalogo", ana).gravar({ sincronizado_em: "x" });
  await metaGlobal("me").gravar({ user_id: "u-ana" });
  await gravarLocal("u-ana:l-1", { linhas: [1], estado: "rascunho" });
  await gravarLocal("u-ana:l-2", { linhas: [], estado: "rascunho" });
  await gravarLocal("u-ana:l-3", { linhas: [1], estado: "enviado" });
  await fila(ana, "f1", "pedido");
  await fila(beto, "f2", "cliente", "revisao");

  assert.deepEqual(await apagarDadosDoAparelho({ manterNaoEnviados: true }), { completo: true });

  assert.equal(avisos, 1, "quem guarda cópia em memória é avisado para soltar");
  assert.equal(await colecao("catalogo", ana).contar(), 0);
  assert.equal(await colecao("clientes", ana).contar(), 0);
  assert.equal(await colecao("clientes", beto).contar(), 0);
  assert.equal(await colecao("formas_pagamento", ana).contar(), 0);
  assert.equal(await meta("catalogo", ana).ler(), undefined);
  assert.equal(await metaGlobal("me").ler(), undefined, "o «quem sou eu» também sai");
  // o que ainda não foi enviado fica, cada um no escopo do seu dono
  assert.deepEqual(await lerLocal("u-ana:l-1"), { linhas: [1], estado: "rascunho" });
  assert.equal(await lerLocal("u-ana:l-2"), undefined, "rascunho vazio não é trabalho a guardar");
  assert.equal(await lerLocal("u-ana:l-3"), undefined, "o histórico «enviado» sai");
  assert.deepEqual((await colecao("fila", ana).listar()).map((i) => i.id), ["f1"]);
  assert.deepEqual((await colecao("fila", beto).listar()).map((i) => i.id), ["f2"]);
  assert.equal(aparelhoApagado(), false, "o aparelho continua guardando: a sessão acabou, não a conta");
  assert.equal(await colecao("catalogo", ana).gravar("novo", { n: 2 }), true);
  desliga();
});

test("apagarDadosDoAparelho() sem opção apaga tudo; depois disso nada recria o banco até reabrirAparelho()", async () => {
  await aparelhoLimpo();
  await colecao("catalogo", ana).gravar("p", { n: 1 });
  await gravarLocal("u-ana:l-1", { linhas: [1], estado: "rascunho" });
  await fila(ana, "f1");
  assert.equal(idb.bancos.size, 1);

  assert.deepEqual(await apagarDadosDoAparelho(), { completo: true });

  assert.equal(aparelhoApagado(), true);
  assert.equal(idb.bancos.size, 0, "o banco inteiro foi removido");
  assert.deepEqual(await contarNaoEnviados(), { pedidos: 0, clientes: 0 });
  assert.equal(await colecao("catalogo", ana).gravar("depois", { n: 1 }), false, "um envio que volta depois da limpeza não grava");
  assert.equal(await colecao("fila", ana).gravar("f2", { id: "f2" }), false);
  assert.equal(await gravarLocal("u-ana:l-9", { linhas: [1] }), false, "gravarLocal diz false (ROB-90) em vez de calar");
  assert.equal(await apagarLocal("u-ana:l-9"), false);
  assert.deepEqual(await colecao("catalogo", ana).listar(), []);
  assert.equal(await colecao("catalogo", ana).aplicar([["x", { n: 1 }]]), false);
  assert.equal(idb.bancos.size, 0, "nada recriou o banco com os dados de quem saiu");

  reabrirAparelho();
  assert.equal(aparelhoApagado(), false);
  assert.deepEqual(await colecao("catalogo", ana).listar(), [], "o que havia não volta");
  assert.equal(await lerLocal("u-ana:l-1"), undefined);
  assert.equal(await colecao("catalogo", ana).gravar("p", { n: 3 }), true, "no próximo login o aparelho volta a guardar");
  assert.deepEqual(await colecao("catalogo", ana).listar(), [{ n: 3 }]);
  assert.equal(idb.bancos.size, 1);
});

// ROB-103: sair num aparelho compartilhado só é «limpo» quando a limpeza completou; a saída continua e quem chama avisa a pessoa.
test("ROB-103: a transação de limpeza que aborta devolve completo: false e a saída segue", async () => {
  await aparelhoLimpo();
  await colecao("catalogo", ana).gravar("p", { n: 1 });
  let avisos = 0;
  const desliga = quandoApagarDados(() => avisos++);
  falha.limpar = true;
  try {
    assert.deepEqual(await apagarDadosDoAparelho({ manterNaoEnviados: true }), { completo: false });
  } finally {
    falha.limpar = false;
    desliga();
  }
  assert.equal(avisos, 1, "o resto não muda: quem guarda cópia em memória ainda é avisado");
  assert.equal(aparelhoApagado(), false);
  assert.equal(await colecao("catalogo", ana).contar(), 1, "o que a transação abortada não limpou continua lá");
  // apagar tudo: quem remove é o `deleteDatabase`; com a limpeza abortando e o banco removido, o aparelho ficou limpo
  falha.limpar = true;
  try {
    assert.deepEqual(await apagarDadosDoAparelho(), { completo: true });
  } finally {
    falha.limpar = false;
  }
  assert.equal(idb.bancos.size, 0);
  reabrirAparelho();
});

test("ROB-103: deleteDatabase bloqueado por outra aba ou com erro devolve completo: false", async () => {
  for (const modo of ["bloqueado", "erro"]) {
    await aparelhoLimpo();
    await colecao("catalogo", ana).gravar("p", { n: 1 });
    falha.apagarBanco = modo;
    try {
      assert.deepEqual(await apagarDadosDoAparelho(), { completo: false }, modo);
    } finally {
      falha.apagarBanco = null;
    }
    assert.equal(aparelhoApagado(), true, "o aparelho recusa escritas mesmo assim");
    assert.equal(idb.bancos.size, 1, "o banco continua no aparelho: a pessoa precisa saber");
  }
  reabrirAparelho();
  assert.deepEqual(await apagarDadosDoAparelho(), { completo: true }, "sem falha, o banco sai e o aviso não aparece");
  assert.equal(idb.bancos.size, 0);
  reabrirAparelho();
});

test("ROB-90 gravarLocal e apagarLocal: true quando o aparelho guardou, false com a cota estourada", async () => {
  const { cota } = await import("./offline-ambiente.mjs");
  assert.equal(await gravarLocal("rasc:cota:1", { linhas: [1] }), true);
  assert.equal(await apagarLocal("rasc:cota:1"), true);
  cota.cheia = true;
  try {
    assert.equal(await gravarLocal("rasc:cota:2", { linhas: [1] }), false);
    assert.equal(await lerLocal("rasc:cota:2"), undefined, "nada ficou gravado");
    assert.equal(await colecao("fila", ana).gravar("cota", { id: "cota" }), false);
  } finally {
    cota.cheia = false;
  }
  assert.equal(await gravarLocal("rasc:cota:2", { linhas: [1] }), true, "a cota liberou");
});

// ROB-94: `blocked` não é falha. Cada teste abre o armazém numa cópia nova do módulo (aparelho recém-aberto) com o relógio simulado.
/** Avança o relógio simulado aos poucos, deixando as promessas e os temporizadores de 0 ms do IndexedDB falso andarem. */
async function avancar(t, ms, passo = 50) {
  for (let i = 0; i < ms; i += passo) {
    t.mock.timers.tick(passo);
    await new Promise((r) => setImmediate(r));
  }
}
/** Espera uma operação do armazém com o relógio simulado, andando 10 ms por vez até ela terminar (os temporizadores de 0 ms do falso dependem disso). */
async function ate(t, promessa) {
  let fim = false;
  const p = promessa.finally(() => (fim = true));
  for (let i = 0; i < 5000 && !fim; i++) {
    t.mock.timers.tick(10);
    await new Promise((r) => setImmediate(r));
  }
  return p;
}
const relogio = (t) => t.mock.timers.enable({ apis: ["setTimeout", "Date"] });
const DAQUI = "rob94";

test("ROB-94: aberto bloqueado por outra aba e liberado em 1 s: o armazém abre e grava (antes: «sem armazém»)", async (t) => {
  const M = await carregar("lib/offline/armazem.ts", `${DAQUI}-liberado`);
  relogio(t);
  bloqueio.ms = 1000;
  try {
    const grava = M.gravarLocal("rob94:liberado", { linhas: [1] });
    await avancar(t, 500); // ainda bloqueado
    assert.equal(await ate(t, grava), true);
    assert.equal(await ate(t, M.aparelhoSemArmazem()), false);
    assert.deepEqual(await ate(t, M.lerLocal("rob94:liberado")), { linhas: [1] });
  } finally {
    bloqueio.ms = null;
  }
});

test("ROB-94: bloqueado por 6 s: desiste aos 5 s (null), recusa nova tentativa antes de 3 s e abre na chamada seguinte", async (t) => {
  const M = await carregar("lib/offline/armazem.ts", `${DAQUI}-bloqueado`);
  relogio(t);
  bloqueio.ms = 6000;
  const antes = bloqueio.aberturas;
  try {
    const primeira = M.gravarLocal("rob94:bloqueado", { linhas: [1] });
    await avancar(t, 4900);
    let resolvida = false;
    primeira.then(() => (resolvida = true));
    await new Promise((r) => setImmediate(r));
    assert.equal(resolvida, false, "ainda espera o success (blocked não é falha)");
    assert.equal(await ate(t, primeira), false, "aos 5 s o temporizador venceu");
    assert.equal(bloqueio.aberturas - antes, 1);

    bloqueio.ms = null; // a outra aba já soltou
    await avancar(t, 1500); // pouco depois da falha; o `success` atrasado da 1ª abertura (aos 6 s) é fechado
    assert.equal(await ate(t, M.aparelhoSemArmazem()), true, "antes de 3 s não martela: ainda «sem armazém»");
    assert.equal(bloqueio.aberturas - antes, 1, "nenhuma abertura nova antes de 3 s");

    await avancar(t, 3000); // mais de 3 s depois da falha
    assert.equal(await ate(t, M.gravarLocal("rob94:bloqueado", { linhas: [2] })), true, "a chamada seguinte tenta de novo e abre");
    assert.equal(bloqueio.aberturas - antes, 2);
    assert.deepEqual(await ate(t, M.lerLocal("rob94:bloqueado")), { linhas: [2] });
  } finally {
    bloqueio.ms = null;
  }
});

test("ROB-94: chamadas juntas durante a espera do bloqueio dividem uma só abertura", async (t) => {
  const M = await carregar("lib/offline/armazem.ts", `${DAQUI}-juntas`);
  relogio(t);
  bloqueio.ms = 1000;
  const antes = bloqueio.aberturas;
  try {
    const todas = Promise.all([M.gravarLocal("rob94:j1", { a: 1 }), M.gravarLocal("rob94:j2", { a: 2 }), M.lerLocal("rob94:j1")]);
    await avancar(t, 500);
    const r = await ate(t, todas);
    assert.deepEqual(r.slice(0, 2), [true, true]);
    assert.equal(bloqueio.aberturas - antes, 1, "uma abertura só para as três chamadas");
  } finally {
    bloqueio.ms = null;
  }
});

test("ROB-94: sem indexedDB o «não deu» fica guardado e nunca tenta de novo (mesmo depois de 3 s)", async (t) => {
  // `semIdb` foi aberto sem IndexedDB; agora o falso existe, mas aquele aparelho já guardou o «não deu»
  relogio(t);
  const antes = bloqueio.aberturas;
  assert.equal(await ate(t, semIdb.aparelhoSemArmazem()), true);
  await avancar(t, 10000);
  assert.equal(await ate(t, semIdb.aparelhoSemArmazem()), true);
  assert.equal(await ate(t, semIdb.colecao("catalogo", ana).gravar("x", { a: 1 })), false);
  assert.equal(bloqueio.aberturas, antes, "não chamou indexedDB.open de novo");
});

// ROB-103: `abrir()` sem conexão por bloqueio/erro passageiro NÃO é «sem IndexedDB»: o banco pode existir com dados que a limpeza não viu.
test("ROB-103: abertura bloqueada: manter não enviados devolve false e apagar tudo ainda remove o banco", async (t) => {
  await aparelhoLimpo();
  await colecao("catalogo", ana).gravar("p", { n: 1 }); // o banco existe e tem dados (aberto por outra aba)
  const M = await carregar("lib/offline/armazem.ts", "rob103-bloqueado");
  relogio(t);
  bloqueio.ms = 60000;
  try {
    assert.deepEqual(await ate(t, M.apagarDadosDoAparelho({ manterNaoEnviados: true })), { completo: false }, "não deu para limpar: avisa");
    assert.equal(idb.bancos.size, 1);
    await avancar(t, 3500); // passa o intervalo entre tentativas: a próxima chamada tenta abrir de novo (e fica bloqueada)
    assert.deepEqual(await ate(t, M.apagarDadosDoAparelho()), { completo: true }, "o deleteDatabase não precisa de conexão e removeu o banco");
    assert.equal(idb.bancos.size, 0);
    assert.equal(M.aparelhoApagado(), true);
  } finally {
    bloqueio.ms = null;
  }
});

test("CAMPO-02: a limpeza de sessão encerrada mantém o pedido que só tem o cliente, sem contá-lo como não enviado", async () => {
  await aparelhoLimpo();
  await gravarLocal("u-ana:l-1", { linhas: [], cliente: { id: "c" }, estado: "rascunho" });
  await gravarLocal("u-ana:l-2", { linhas: [], estado: "rascunho" });
  assert.equal((await contarNaoEnviados()).pedidos, 0);
  await apagarDadosDoAparelho({ manterNaoEnviados: true });
  assert.deepEqual(await lerLocal("u-ana:l-1"), { linhas: [], cliente: { id: "c" }, estado: "rascunho" });
  assert.equal(await lerLocal("u-ana:l-2"), undefined);
});
