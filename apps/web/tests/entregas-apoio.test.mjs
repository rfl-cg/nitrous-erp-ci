import assert from "node:assert/strict";
import test from "node:test";
import { carregar } from "./offline-ambiente.mjs";

// TEST-96: o leitor da separação (Modo vendedor, LX-07). `acharLinha` decide QUAL linha da carga o código lido soma; `proximoSeparado` (a conta)
// já tem teste no `offline-entregas.test.mjs`, aqui fica a ESCOLHA da linha. O código de barras é casado por `casarCodigo` (`codigo-produto.test.mjs`).
// `entregas-apoio.ts` importa só tipos e `lib/codigo-produto`, então o `carregar` do TEST-89 o abre sem navegador.

const { acharLinha, linhasParaLer, nomeLinha } = await carregar("pages/campo/entregas-apoio.ts");

// EAN-13 reais (dígito verificador certo): se o teste usasse um inválido o `casarCodigo` devolveria `invalido` e esconderia o defeito.
const EAN_A = "7891000100103";
const EAN_B = "7891910000197";

const item = (id, codigo_barras, quantidade, separado, extra = {}) => ({ id, codigo_barras, nome: `Produto ${id}`, quantidade, separado, ...extra });
const parada = (id, itens) => ({ id, ordem: 1, status: "pendente", itens });
const carga = (...paradas) => ({ id: "carga-1", status: "separando", paradas });
const ids = (r) => r.linha?.id;

test("acharLinha: o código de barras acha a linha, com o item e a parada de origem", () => {
  const c = carga(parada("p1", [item("i1", EAN_A, "3.000", "0.000"), item("i2", EAN_B, "1.000", "0.000")]));
  const r = acharLinha(c, EAN_B);
  assert.equal(r.conhecido, true);
  assert.equal(ids(r), "i2");
  assert.equal(r.linha.parada, "p1");
  assert.equal(r.linha.ref, c.paradas[0].itens[1], "ref é o próprio item da carga (quem soma grava nele)");
  assert.equal(r.codigo, EAN_B);
});

test("acharLinha: código alfanumérico no campo de código de barras casa pelo exato; o `codigo` interno vai sempre vazio", () => {
  // `linhasParaLer` manda `codigo: ""` (o item da separação só tem `codigo_barras`): é por ele que um SKU, se for o que está lá, casa.
  const c = carga(parada("p1", [item("i1", "SKU-001", "2.000", "0.000")]));
  const r = acharLinha(c, "SKU-001");
  assert.equal(r.conhecido, true);
  assert.equal(ids(r), "i1");
  assert.equal(acharLinha(c, "SKU-002").conhecido, false);
});

test("acharLinha: linha completa é pulada e o próximo item com o mesmo código é o achado", () => {
  const c = carga(parada("p1", [item("i1", EAN_A, "2.000", "2.000"), item("i2", EAN_A, "2.000", "1.000")]));
  const r = acharLinha(c, EAN_A);
  assert.equal(ids(r), "i2", "i1 já está completa");
  assert.equal(r.conhecido, true);
});

test("acharLinha: separado acima do pedido também conta como completa", () => {
  const c = carga(parada("p1", [item("i1", EAN_A, "2.000", "2.500"), item("i2", EAN_A, "2.000", "0.000")]));
  assert.equal(ids(acharLinha(c, EAN_A)), "i2");
});

test("acharLinha: o mesmo código em duas paradas acha a primeira com saldo, na ordem da carga", () => {
  const c = carga(parada("p1", [item("i1", EAN_A, "2.000", "0.000")]), parada("p2", [item("i2", EAN_A, "2.000", "0.000")]));
  assert.equal(ids(acharLinha(c, EAN_A)), "i1");
  assert.equal(acharLinha(c, EAN_A).linha.parada, "p1");
  // a 1ª enche: a leitura seguinte vai para a 2ª parada
  c.paradas[0].itens[0].separado = "2.000";
  const r = acharLinha(c, EAN_A);
  assert.equal(ids(r), "i2");
  assert.equal(r.linha.parada, "p2");
});

test("acharLinha: código desconhecido → conhecido false, sem linha, e o código volta limpo", () => {
  const c = carga(parada("p1", [item("i1", EAN_A, "2.000", "0.000")]));
  const r = acharLinha(c, `  ${EAN_B}  `);
  assert.equal(r.conhecido, false);
  assert.equal(r.linha, undefined);
  assert.equal(r.codigo, EAN_B, "espaços das pontas saem");
  assert.deepEqual(acharLinha(c, ""), { linha: undefined, conhecido: false, codigo: "" });
});

test("acharLinha: código conhecido sem saldo → conhecido true e linha vazia («já separado»)", () => {
  const c = carga(parada("p1", [item("i1", EAN_A, "2.000", "2.000")]), parada("p2", [item("i2", EAN_A, "1.000", "1.000")]));
  const r = acharLinha(c, EAN_A);
  assert.equal(r.conhecido, true, "existe na carga: a tela diz «já separado», não «não é desta carga»");
  assert.equal(r.linha, undefined);
  assert.equal(r.codigo, EAN_A);
});

test("acharLinha: espaços, hífen e caixa não mudam o achado", () => {
  const c = carga(parada("p1", [item("i1", "br-0011", "1.000", "0.000"), item("i2", EAN_A, "1.000", "0.000")]));
  assert.equal(ids(acharLinha(c, "  BR0011 ")), "i1");
  assert.equal(ids(acharLinha(c, " br 0011")), "i1");
  assert.equal(ids(acharLinha(c, `\t${EAN_A}\n`)), "i2");
});

test("acharLinha: o saldo é comparado como número (3 casas), não como texto", () => {
  // «10.000» < «9.000» como texto: a linha com 9 de 10 separados ainda tem saldo
  const c = carga(parada("p1", [item("i1", EAN_A, "10.000", "9.000")]));
  assert.equal(ids(acharLinha(c, EAN_A)), "i1");
  c.paradas[0].itens[0].separado = "10.000";
  assert.equal(acharLinha(c, EAN_A).linha, undefined);
});

test("acharLinha: carga sem paradas ou sem itens → nada conhecido, sem erro", () => {
  assert.deepEqual(acharLinha(carga(), EAN_A), { linha: undefined, conhecido: false, codigo: EAN_A });
  assert.deepEqual(acharLinha(carga(parada("p1", [])), EAN_A), { linha: undefined, conhecido: false, codigo: EAN_A });
});

test("linhasParaLer: uma linha por item, na ordem das paradas, no formato do casarCodigo", () => {
  const c = carga(parada("p1", [item("i1", EAN_A, "1.000", "0.000"), item("i2", EAN_B, "1.000", "0.000")]), parada("p2", [item("i3", EAN_A, "1.000", "0.000")]));
  const l = linhasParaLer(c);
  assert.deepEqual(l.map((x) => [x.id, x.parada, x.codigo_barras, x.codigo]), [
    ["i1", "p1", EAN_A, ""],
    ["i2", "p1", EAN_B, ""],
    ["i3", "p2", EAN_A, ""],
  ]);
  assert.equal(l[2].ref, c.paradas[1].itens[0]);
  assert.deepEqual(linhasParaLer(carga()), []);
});

test("nomeLinha: nome com a variação quando há, só o nome quando não", () => {
  assert.equal(nomeLinha({ nome: "Camisa" }), "Camisa");
  assert.equal(nomeLinha({ nome: "Camisa", variacao: "" }), "Camisa", "variação vazia não deixa «·» sobrando");
  assert.equal(nomeLinha({ nome: "Camisa", variacao: "M · Azul" }), "Camisa · M · Azul");
});
