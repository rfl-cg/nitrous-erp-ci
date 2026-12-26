import assert from "node:assert/strict";
import test from "node:test";
import { carregar } from "./offline-ambiente.mjs";

// ROB-132: o cadastro de cliente feito sem sinal guarda e mostra o documento inteiro. Só com os números, o CNPJ alfanumérico nunca
// sincronizava ou, com 3 letras, subia como o CPF de outra pessoa. `enfileirarCliente` usa `inputDaFila` e `deInput` (regras puras).
const { inputDaFila, deInput } = await carregar("pages/campo/fila-campo-regras.ts");

const pj = { tipo_pessoa: "PJ", nome: "Atacado Letras", documento: "12.abc.345/01de-35", celular: "75999990001" };

test("CNPJ alfanumérico: vai para a fila e para a tela com as letras, em maiúsculas", () => {
  assert.equal(inputDaFila(pj).documento, "12ABC34501DE35");
  const c = deInput("tmp-1", pj);
  assert.equal(c.documento, "12ABC34501DE35");
  assert.equal(c.documentoFormatado, "12.ABC.345/01DE-35");
  assert.equal(c.provisorio, true);
  assert.equal(c.telefone, "75999990001");
  assert.equal(pj.documento, "12.abc.345/01de-35", "o cadastro digitado não muda");
});

test("CPF e CNPJ numéricos saem como antes; vazio não vai; estrangeiro como digitado", () => {
  const pf = { tipo_pessoa: "PF", nome: "Ana", documento: "123.456.789-09" };
  assert.equal(inputDaFila(pf).documento, "12345678909");
  assert.equal(deInput("tmp-2", pf).documentoFormatado, "123.456.789-09");
  // letra que a máscara do CPF esconde não sobe nem aparece, como no servidor
  assert.equal(inputDaFila({ ...pf, documento: "123.456.789-09a" }).documento, "12345678909");
  assert.equal(deInput("tmp-5", { ...pf, documento: "123.456.789-09a" }).documentoFormatado, "123.456.789-09");
  assert.equal(inputDaFila({ tipo_pessoa: "PJ", nome: "Loja", documento: "04.221.987/0001-25" }).documento, "04221987000125");
  assert.equal(inputDaFila({ tipo_pessoa: "PF", nome: "Sem" }).documento, undefined);
  assert.equal(deInput("tmp-3", { tipo_pessoa: "PF", nome: "Sem" }).documentoFormatado, undefined);
  const ex = { tipo_pessoa: "EX", nome: "Foreign Co", documento: "ab-12.345" };
  assert.equal(inputDaFila(ex).documento, "ab-12.345");
  assert.equal(deInput("tmp-4", ex).documentoFormatado, "ab-12.345");
});
