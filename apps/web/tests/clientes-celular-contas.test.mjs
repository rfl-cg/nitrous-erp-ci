import assert from "node:assert/strict";
import test from "node:test";
import { impedimentoDoLote } from "../src/pages/cadastros/lote.ts";
import { creditoDoCadastro, sobraDoCadastro } from "../src/pages/campo/credito.ts";

// CEL-04: o crédito da ficha sem o Cliente 360 e o limite da seleção em lote.
const base = { limite_credito: "1000.00", limite_em_uso: "0.00", limite_comprometido: "0.00", rede: null };

test("as vendas aprovadas sem financeiro também ocupam o limite", () => {
  assert.deepEqual(creditoDoCadastro({ ...base, limite_comprometido: "800.00" }), { limite: "1000.00", em_uso: "800.00", disponivel: "200.00" });
});
test("na rede vale o limite da rede, mesmo sem limite próprio; estouro não vira disponível negativo", () => {
  assert.deepEqual(creditoDoCadastro({ ...base, limite_credito: null, limite_em_uso: "300.00", rede: { limite: "5000.00" } }), { limite: "5000.00", em_uso: "300.00", disponivel: "4700.00" });
  assert.equal(creditoDoCadastro({ ...base, limite_em_uso: "1200.00" }).disponivel, "0.00");
});
test("sem limite não há disponível", () => {
  assert.deepEqual(creditoDoCadastro({ ...base, limite_credito: undefined }), { limite: null, em_uso: "0.00", disponivel: null });
  assert.equal(creditoDoCadastro({ ...base, rede: { limite: "" } }).limite, null);
});
test("a ação em lote exige ao menos um e aceita até mil", () => {
  assert.equal(impedimentoDoLote(0, "um cliente", "clientes"), "Selecione um cliente");
  assert.equal(impedimentoDoLote(1000, "um cliente", "clientes"), null);
  assert.equal(impedimentoDoLote(1001, "um cliente", "clientes"), "Selecione no máximo 1.000 clientes");
});

test("limite zero só vira R$ 0,00 quando o servidor diz que ele vale", () => {
  const zero = { ...base, limite_credito: "0.00", limite_em_uso: "50.00" };
  assert.deepEqual(creditoDoCadastro(zero), { limite: null, em_uso: "50.00", disponivel: null });
  assert.equal(sobraDoCadastro(zero), null);
  assert.deepEqual(creditoDoCadastro({ ...zero, limite_zero_vale: true }), { limite: "0.00", em_uso: "50.00", disponivel: "0.00" });
  assert.equal(sobraDoCadastro({ ...zero, limite_zero_vale: true }), -50);
  assert.deepEqual(creditoDoCadastro({ ...base, limite_zero_vale: true }), { limite: "1000.00", em_uso: "0.00", disponivel: "1000.00" });
});
test("a sobra é negativa quando o uso passa do limite", () => {
  assert.equal(sobraDoCadastro({ ...base, limite_em_uso: "1200.00" }), -200);
  assert.equal(sobraDoCadastro({ ...base, limite_comprometido: "300.00" }), 700);
});
