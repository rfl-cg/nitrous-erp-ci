import assert from "node:assert/strict";
import test from "node:test";
import { carregar } from "./offline-ambiente.mjs";

// TEST-98: o cadastro de cliente do Modo vendedor (`pages/campo/cliente.ts`): a busca por dígitos, o mapeamento do cliente do servidor,
// os clientes recentes do aparelho (por vendedor, até 6, sem a situação financeira) e as contas do aviso de pedidos hoje e do crédito.
// O código é o de produção (o `cliente.ts` carrega no Node, sem extrair nada); o armazenamento é o `localStorage` de mentira do `armazenamento.test.mjs`.

const { termoBusca, deResumo, dePessoa, lerRecentes, lembrarRecente, rotuloPedidosHoje, pedidosHojeFalharam, creditoDisponivel, docDe } = await carregar("pages/campo/cliente.ts");

/** `localStorage` de mentira em memória (ou que lança em toda chamada, como o armazenamento bloqueado). */
function falso({ lanca = false } = {}) {
  const m = new Map();
  const talvez = () => { if (lanca) throw new DOMException("bloqueado", "SecurityError"); };
  return {
    getItem(k) { talvez(); return m.has(k) ? m.get(k) : null; },
    setItem(k, v) { talvez(); m.set(k, String(v)); },
    removeItem(k) { talvez(); m.delete(k); },
    _m: m,
  };
}
function com(local, fn) {
  const orig = Object.getOwnPropertyDescriptor(globalThis, "localStorage");
  Object.defineProperty(globalThis, "localStorage", { configurable: true, value: local });
  try { return fn(); } finally { if (orig) Object.defineProperty(globalThis, "localStorage", orig); else delete globalThis.localStorage; }
}
const CHAVE = (id) => `nitrous:campo:clientes-recentes:${id}`;
const cli = (n, extra = {}) => ({ id: `c${n}`, nome: `Cliente ${n}`, ...extra });

test("termoBusca: só números e pontuação com 3 ou mais dígitos busca pelos dígitos; o resto, o texto aparado", () => {
  assert.equal(termoBusca("12.345.678/0001-90"), "12345678000190"); // CNPJ com máscara
  assert.equal(termoBusca("(11) 99999-0000"), "11999990000"); // telefone com máscara
  assert.equal(termoBusca("+55 11 99999-0000"), "5511999990000");
  assert.equal(termoBusca("  123  "), "123"); // 3 dígitos é o mínimo
  assert.equal(termoBusca("12"), "12"); // 2 dígitos: segue o texto
  assert.equal(termoBusca("(1)"), "(1)"); // pontuação não conta
  assert.equal(termoBusca("  João da Silva  "), "João da Silva"); // nome: só apara
  assert.equal(termoBusca("loja 123"), "loja 123"); // letra junto: texto, não dígitos
  assert.equal(termoBusca("123abc"), "123abc");
  assert.equal(termoBusca("   "), "");
  assert.equal(termoBusca(""), "");
});

test("deResumo: o resumo da lista vira ClienteCampo; texto vazio vira undefined e o telefone é o celular, senão o fixo", () => {
  const r = { id: "p1", nome: "Mercadinho", razao_social: "Mercadinho LTDA", documento: "12345678000190", documento_formatado: "12.345.678/0001-90", cidade: "Maceió", uf: "AL", celular: "82999990000", telefone: "8233330000", situacao: "ok" };
  assert.deepEqual(deResumo(r), { id: "p1", nome: "Mercadinho", razaoSocial: "Mercadinho LTDA", documento: "12345678000190", documentoFormatado: "12.345.678/0001-90", cidade: "Maceió", uf: "AL", telefone: "82999990000", situacao: "ok" });
  assert.equal(deResumo({ ...r, celular: "" }).telefone, "8233330000");
  const vazio = deResumo({ id: "p2", nome: "Sem dados", razao_social: "", documento: "", documento_formatado: "", cidade: "", uf: "", celular: "", telefone: "", situacao: "" });
  assert.deepEqual(vazio, { id: "p2", nome: "Sem dados", razaoSocial: undefined, documento: undefined, documentoFormatado: undefined, cidade: undefined, uf: undefined, telefone: undefined, situacao: "" });
});

test("dePessoa: cidade e UF vêm do endereço principal; o campo vazio dele cai no do primeiro endereço; sem situação", () => {
  const p = { id: "p1", nome: "Mercadinho", razao_social: "", documento: "123", documento_formatado: "", celular: "", telefone: "8233330000" };
  const dois = [{ cidade: "Recife", uf: "PE" }, { principal: true, cidade: "Maceió", uf: "AL" }];
  const c = dePessoa({ ...p, enderecos: dois });
  assert.equal(c.cidade, "Maceió"); // o marcado principal, mesmo não sendo o primeiro
  assert.equal(c.uf, "AL");
  assert.equal(c.telefone, "8233330000");
  assert.equal(c.razaoSocial, undefined);
  assert.equal(c.documentoFormatado, undefined);
  assert.equal("situacao" in c, false);
  const cai = dePessoa({ ...p, enderecos: [{ cidade: "Recife", uf: "PE" }, { principal: true, cidade: "", uf: "" }] });
  assert.equal(cai.cidade, "Recife"); // o principal está em branco: cai no primeiro
  assert.equal(cai.uf, "PE");
  const sem = dePessoa({ ...p, enderecos: [] });
  assert.equal(sem.cidade, undefined);
  assert.equal(sem.uf, undefined);
  assert.equal(dePessoa(p).cidade, undefined); // sem a lista de endereços
});

test("recentes: o mais novo primeiro, sem repetir, até 6, sem a situação, separados por vendedor", () => {
  const l = falso();
  com(l, () => {
    for (let i = 1; i <= 8; i++) lembrarRecente("u1", cli(i, { situacao: "bloqueado", cidade: "Maceió" }));
    const lista = lerRecentes("u1");
    assert.deepEqual(lista.map((c) => c.id), ["c8", "c7", "c6", "c5", "c4", "c3"]); // 6 no máximo, c1 e c2 saíram
    assert.equal(lista.every((c) => !("situacao" in c)), true); // a situação financeira muda: não vai para o aparelho
    assert.equal(lista[0].cidade, "Maceió"); // o resto do cliente fica
    assert.equal(l._m.get(CHAVE("u1")).includes("situacao"), false);
    lembrarRecente("u1", cli(4, { nome: "Cliente 4 (nome novo)" })); // repetido: sobe para o topo, sem duplicar
    const de = lerRecentes("u1");
    assert.deepEqual(de.map((c) => c.id), ["c4", "c8", "c7", "c6", "c5", "c3"]);
    assert.equal(de[0].nome, "Cliente 4 (nome novo)");
    assert.deepEqual(lerRecentes("u2"), []); // outro vendedor, outra lista
    lembrarRecente("u2", cli(9));
    assert.deepEqual(lerRecentes("u2").map((c) => c.id), ["c9"]);
    assert.equal(lerRecentes("u1").length, 6);
  });
});

test("recentes: cadastro provisório não entra, sem vendedor não guarda nem lê, e lixo guardado é descartado", () => {
  const l = falso();
  com(l, () => {
    lembrarRecente("u1", cli(1, { provisorio: true })); // o cadastro sem sinal ainda não tem id de verdade
    assert.equal(l._m.size, 0);
    lembrarRecente(undefined, cli(2));
    lembrarRecente("", cli(2));
    assert.equal(l._m.size, 0);
    assert.deepEqual(lerRecentes(undefined), []);
    assert.deepEqual(lerRecentes(""), []);
    l.setItem(CHAVE("u1"), JSON.stringify([cli(3), null, { id: 4, nome: "id sem texto" }, { id: "c5" }, cli(6)]));
    assert.deepEqual(lerRecentes("u1").map((c) => c.id), ["c3", "c6"]); // só quem tem id e nome de texto
    l.setItem(CHAVE("u1"), "{isso não é uma lista");
    assert.deepEqual(lerRecentes("u1"), []);
    l.setItem(CHAVE("u1"), JSON.stringify({ id: "c1", nome: "objeto, não lista" }));
    assert.deepEqual(lerRecentes("u1"), []);
  });
});

test("recentes: sem armazenamento (bloqueado ou ausente) não lança: só não lembra", () => {
  com(falso({ lanca: true }), () => {
    assert.doesNotThrow(() => lembrarRecente("u1", cli(1)));
    assert.deepEqual(lerRecentes("u1"), []);
  });
  const orig = Object.getOwnPropertyDescriptor(globalThis, "localStorage");
  delete globalThis.localStorage;
  try {
    assert.doesNotThrow(() => lembrarRecente("u1", cli(1)));
    assert.deepEqual(lerRecentes("u1"), []);
  } finally { if (orig) Object.defineProperty(globalThis, "localStorage", orig); }
});

test("rotuloPedidosHoje: singular e plural", () => {
  assert.equal(rotuloPedidosHoje(1), "1 pedido hoje");
  assert.equal(rotuloPedidosHoje(2), "2 pedidos hoje");
  assert.equal(rotuloPedidosHoje(10), "10 pedidos hoje");
});

test("pedidosHojeFalharam: só quando a consulta errou, não há dado e o erro não é de rede (sem sinal o aviso some de propósito)", () => {
  // o `navigator` do Node não tem `onLine` (o código de produção lê isso como «sem rede»): o teste põe o do navegador, com sinal
  const orig = Object.getOwnPropertyDescriptor(globalThis, "navigator");
  Object.defineProperty(globalThis, "navigator", { configurable: true, value: { onLine: true } });
  try {
    const rede = new TypeError("Failed to fetch");
    const servidor = new Error("500");
    assert.equal(pedidosHojeFalharam({ isError: true, data: undefined, error: servidor }), true);
    assert.equal(pedidosHojeFalharam({ isError: true, data: undefined, error: rede }), false); // sem sinal
    assert.equal(pedidosHojeFalharam({ isError: true, data: {}, error: servidor }), false); // ainda há o dado da última vez
    assert.equal(pedidosHojeFalharam({ isError: false, data: undefined, error: null }), false); // carregando
    assert.equal(pedidosHojeFalharam({ isError: false, data: {}, error: null }), false);
    Object.defineProperty(globalThis, "navigator", { configurable: true, value: { onLine: false } });
    assert.equal(pedidosHojeFalharam({ isError: true, data: undefined, error: servidor }), false); // aparelho sem rede: qualquer erro é «sem sinal»
  } finally {
    if (orig) Object.defineProperty(globalThis, "navigator", orig); else delete globalThis.navigator;
  }
});

test("creditoDisponivel: sem limite devolve null; com limite, o limite menos o que está em uso", () => {
  assert.equal(creditoDisponivel(undefined, "100"), null);
  assert.equal(creditoDisponivel("", "100"), null);
  assert.equal(creditoDisponivel("0", "100"), null); // zero = sem limite definido
  assert.equal(creditoDisponivel("0.00", undefined), null);
  assert.equal(creditoDisponivel("-5", "0"), null);
  assert.equal(creditoDisponivel("abc", "0"), null);
  assert.equal(creditoDisponivel("1000", "250.50"), 749.5);
  assert.equal(creditoDisponivel("1000", undefined), 1000); // nada em uso
  assert.equal(creditoDisponivel("1000", ""), 1000);
  assert.equal(creditoDisponivel("1000", "x"), 1000); // em uso ilegível conta zero
  assert.equal(creditoDisponivel("1000", "1500"), -500); // estourou: negativo (quem mostra decide o aviso)
  // limite zero que o servidor diz valer (`limite_zero_vale`) é um limite de R$ 0,00
  assert.equal(creditoDisponivel(undefined, "50", true), -50);
  assert.equal(creditoDisponivel("0.00", undefined, true), 0);
  assert.equal(creditoDisponivel("1000", "250", true), 750);
});

test("docDe: o documento formatado do servidor, senão o formatado aqui, senão vazio", () => {
  assert.equal(docDe({ id: "1", nome: "x", documentoFormatado: "12.345.678/0001-90", documento: "99" }), "12.345.678/0001-90");
  assert.equal(docDe({ id: "1", nome: "x", documento: "12345678000190" }), "12.345.678/0001-90");
  assert.equal(docDe({ id: "1", nome: "x" }), "");
});
