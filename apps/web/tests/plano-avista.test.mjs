import assert from "node:assert/strict";
import test from "node:test";
import { carregar } from "./offline-ambiente.mjs";

// sobras-55: passar do à vista ao parcelado guarda a conta do plano já escolhida; a que a pessoa mudou numa parcela fica.
const { cronograma, manterPlano, seguirPlanoAvista } = await carregar("pages/vendas/blocos-calculo.ts");

const novas = () => cronograma(100, 3, 30, "2026-12-10", "f1");
const contas = (ps) => ps.map((p) => p.plano_conta_id);

test("vindo do à vista, todas as parcelas herdam a conta", () => {
  assert.deepEqual(contas(manterPlano(novas(), [], { id: "x", nome: "Conta X" })), ["x", "x", "x"]);
  assert.deepEqual(contas(manterPlano(novas(), [], { id: "", nome: "" })), [undefined, undefined, undefined]);
});

test("regerar mantém a conta de cada parcela e não espalha a do à vista", () => {
  const antes = [{ ...novas()[0], plano_conta_id: "y" }, novas()[1]];
  // sem vir do à vista, nada é espalhado
  assert.deepEqual(contas(manterPlano(novas(), antes)), ["y", undefined, undefined]);
});

test("parcela acrescentada num parcelamento vindo do à vista herda a conta; a que já existia fica como estava", () => {
  const antes = [{ ...novas()[0], plano_conta_id: "y" }, novas()[1]];
  assert.deepEqual(contas(manterPlano(novas(), antes, { id: "x", nome: "Conta X" })), ["y", undefined, "x"]);
});

test("volta ao parcelado: só as parcelas com a conta herdada acompanham a troca", () => {
  const parcelas = [{ ...novas()[0], plano_conta_id: "x" }, { ...novas()[1], plano_conta_id: "y" }, novas()[2]];
  assert.deepEqual(contas(seguirPlanoAvista(parcelas, "x", { id: "z", nome: "Conta Z" })), ["z", "y", undefined]);
  assert.deepEqual(contas(seguirPlanoAvista(parcelas, "", { id: "z", nome: "Conta Z" })), ["x", "y", "z"]);
  assert.equal(seguirPlanoAvista(parcelas, null, { id: "z", nome: "Conta Z" }), parcelas);
});
