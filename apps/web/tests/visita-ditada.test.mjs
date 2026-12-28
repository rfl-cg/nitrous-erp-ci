import assert from "node:assert/strict";
import test from "node:test";
import { aplicarRascunho } from "../src/pages/campo/visita-ditada-regras.ts";

const LISTA = ["Comprador ausente", "Estoque cheio", "Preço", "Loja fechada", "Já comprou com outro", "Outro"];
const vazio = { resultado: null, motivos: [], nota: "", proxima: "" };

test("a fala completa preenche resultado, motivo, observação e próxima visita", () => {
  const r = { resultado: "sem_pedido", motivos: ["Estoque cheio"], nota: "Quer ver a linha nova.", proxima_visita: "2027-01-02" };
  assert.deepEqual(aplicarRascunho(vazio, r, LISTA), { resultado: "sem_pedido", motivos: ["Estoque cheio"], nota: "Quer ver a linha nova.", proxima: "2027-01-02" });
});

test("o que a fala não disse fica como a pessoa deixou", () => {
  const atual = { resultado: "pedido", motivos: [], nota: "Cliente simpático.", proxima: "2027-02-01" };
  const r = { resultado: "", motivos: [], nota: "", proxima_visita: "" };
  assert.deepEqual(aplicarRascunho(atual, r, LISTA), atual);
});

test("a observação dita entra depois da que a pessoa já digitou, sem passar de 500 caracteres", () => {
  const atual = { ...vazio, nota: "Cliente simpático." };
  assert.equal(aplicarRascunho(atual, { resultado: "", nota: "Quer ver a linha nova.", proxima_visita: "" }, LISTA).nota, "Cliente simpático. Quer ver a linha nova.");
  const longa = "x".repeat(600);
  assert.equal(aplicarRascunho(vazio, { resultado: "", nota: longa, proxima_visita: "" }, LISTA).nota.length, 500);
});

test("motivo fora da lista da tela não entra, e vender limpa os motivos", () => {
  const r = { resultado: "sem_pedido", motivos: ["Estoque cheio", "DROP TABLE"], nota: "", proxima_visita: "" };
  assert.deepEqual(aplicarRascunho(vazio, r, LISTA).motivos, ["Estoque cheio"]);
  const v = { resultado: "pedido", motivos: ["Estoque cheio"], nota: "", proxima_visita: "" };
  assert.deepEqual(aplicarRascunho({ ...vazio, resultado: "sem_pedido", motivos: ["Preço"] }, v, LISTA), { resultado: "pedido", motivos: [], nota: "", proxima: "" });
});

test("data fora do formato não entra", () => {
  assert.equal(aplicarRascunho(vazio, { resultado: "", nota: "", proxima_visita: "amanhã" }, LISTA).proxima, "");
  assert.equal(aplicarRascunho({ ...vazio, proxima: "2027-03-01" }, { resultado: "", nota: "", proxima_visita: "" }, LISTA).proxima, "2027-03-01");
});
