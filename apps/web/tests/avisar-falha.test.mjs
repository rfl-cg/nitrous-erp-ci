import assert from "node:assert/strict";
import test from "node:test";
import { ApiError } from "@nitrous/api-client";
import { avisarFalha } from "../src/lib/avisar-falha.ts";
import { MSG_SEM_CONEXAO } from "../src/lib/erro.ts";

// ROB-86: o núcleo do `useAvisarFalha` (o aviso que faltava quando a API recusa uma ação de botão).
Object.defineProperty(globalThis, "navigator", { value: { onLine: true }, configurable: true });
const api409 = new ApiError(409, { type: "x", title: "t", status: 409, detail: "A chave já foi revogada" });
const mensagens = () => {
  const lista = [];
  return { lista, avisar: (m) => lista.push(m) };
};

test("avisarFalha: ação que resolve não avisa e repassa os argumentos", async () => {
  const { lista, avisar } = mensagens();
  const vistos = [];
  await avisarFalha(async (a, b) => { vistos.push([a, b]); }, "Não foi possível excluir.", avisar)("x", 2);
  assert.deepEqual(vistos, [["x", 2]]);
  assert.deepEqual(lista, []);
});

test("avisarFalha: ApiError mostra a mensagem da API e não relança", async () => {
  const { lista, avisar } = mensagens();
  await avisarFalha(async () => { throw api409; }, "Não foi possível revogar a chave.", avisar)();
  assert.deepEqual(lista, ["A chave já foi revogada"]);
});

test("avisarFalha: TypeError que não é de rede usa o texto padrão", async () => {
  const { lista, avisar } = mensagens();
  await avisarFalha(async () => { throw new TypeError("x is not a function"); }, "Não foi possível excluir.", avisar)();
  assert.deepEqual(lista, ["Não foi possível excluir."]);
});

test("avisarFalha: a rede caída vira o «Sem conexão…»", async () => {
  const { lista, avisar } = mensagens();
  await avisarFalha(async () => { throw new TypeError("Failed to fetch"); }, "Não foi possível excluir.", avisar)();
  assert.deepEqual(lista, [MSG_SEM_CONEXAO]);
});

test("avisarFalha: ação síncrona que lança também é avisada", async () => {
  const { lista, avisar } = mensagens();
  await avisarFalha(() => { throw new Error("boom"); }, "Não foi possível enviar.", avisar)();
  assert.deepEqual(lista, ["Não foi possível enviar."]);
});

test("avisarFalha: depois da falha o que vinha depois do await não roda (o sucesso não é avisado)", async () => {
  const { lista, avisar } = mensagens();
  let sucesso = false;
  await avisarFalha(async () => { await Promise.reject(api409); sucesso = true; }, "x", avisar)();
  assert.equal(sucesso, false);
  assert.equal(lista.length, 1);
});
