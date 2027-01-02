import assert from "node:assert/strict";
import test from "node:test";
import { ApiError } from "@nitrous/api-client";
import { aoSalvarEmOutraLoja, criarIntencao } from "../src/lib/idempotencia.ts";

const erro = (status) => new ApiError(status, { title: "x", status });

test("a mesma chave vale no segundo toque depois de falha de rede e troca depois de sucesso", async () => {
  const executar = criarIntencao();
  const chaves = [];
  await assert.rejects(executar({ a: 1 }, async (k) => (chaves.push(k), Promise.reject(new TypeError("rede")))));
  await executar({ a: 1 }, async (k) => chaves.push(k));
  await executar({ a: 1 }, async (k) => chaves.push(k));
  assert.equal(chaves[0], chaves[1]);
  assert.notEqual(chaves[1], chaves[2]);
});

test("5xx e 409 mantêm a chave; 4xx e corpo diferente trocam", async () => {
  const executar = criarIntencao();
  const k = [];
  const falha = (s) => async (c) => (k.push(c), Promise.reject(erro(s)));
  await assert.rejects(executar({ a: 1 }, falha(503)));
  await assert.rejects(executar({ a: 1 }, falha(409)));
  assert.equal(k[0], k[1]);
  await assert.rejects(executar({ a: 1 }, falha(422)));
  assert.equal(k[1], k[2]);
  await assert.rejects(executar({ a: 1 }, falha(400)));
  assert.notEqual(k[2], k[3]);
  await assert.rejects(executar({ a: 2 }, falha(503)));
  assert.notEqual(k[3], k[4]);
});

test("limpar() descarta a chave pendente (janela fechada de propósito)", async () => {
  const executar = criarIntencao();
  const chaves = [];
  await assert.rejects(executar({ valor: "40,00" }, async (k) => (chaves.push(k), Promise.reject(new TypeError("rede")))));
  executar.limpar();
  await executar({ valor: "40,00" }, async (k) => chaves.push(k));
  assert.equal(chaves.length, 2);
  assert.notEqual(chaves[0], chaves[1]);
});

test("LOJA-75: a recusa «salva em outra loja» só gera chave nova quando a pessoa confirma", async () => {
  const recusa = () => new ApiError(409, { title: "x", status: 409, type: "/problemas/salva-em-outra-loja", detail: "já salva" });
  const executar = criarIntencao();
  const k = [];
  const enviar = async (c) => (k.push(c), k.length < 3 ? Promise.reject(recusa()) : "salvo");
  aoSalvarEmOutraLoja(async () => false);
  await assert.rejects(executar({ a: 1 }, enviar));
  aoSalvarEmOutraLoja(async () => true);
  assert.equal(await executar({ a: 1 }, enviar), "salvo");
  assert.equal(k[0], k[1]);
  assert.notEqual(k[1], k[2]);
  aoSalvarEmOutraLoja(async () => false);
});
