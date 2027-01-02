import assert from "node:assert/strict";
import test from "node:test";
import { ApiError } from "@nitrous/api-client";
import { MSG_VERSAO, envioDaResposta, envioFalhou, passageiro } from "../src/lib/offline/envio.ts";

// DUP-86: a regra única da «falha passageira» dos envios do campo, em tabela.
// [status, sem opções, { emAndamento } (pedido guardado), { sessao } (assinatura), as duas (fila do campo: envioFalhou)]
const TABELA = [
  [200, false, false, false, false],
  [401, false, false, true, true],
  [403, false, false, false, false],
  [404, false, false, false, false],
  [408, true, true, true, true],
  [409, false, true, false, true],
  [422, false, false, false, false],
  [429, true, true, true, true],
  [500, true, true, true, true],
  [502, true, true, true, true],
  [503, true, true, true, true],
  [504, true, true, true, true],
];

test("passageiro: 5xx, 429 e 408 sempre; 409 só com emAndamento; 401 só com sessao", () => {
  for (const [status, sem, andamento, sessao, ambas] of TABELA) {
    assert.equal(passageiro(status), sem, `${status} sem opções`);
    assert.equal(passageiro(status, { emAndamento: true }), andamento, `${status} emAndamento`);
    assert.equal(passageiro(status, { sessao: true }), sessao, `${status} sessao`);
    assert.equal(passageiro(status, { emAndamento: true, sessao: true }), ambas, `${status} ambas`);
  }
});

test("408 (prazo estourado): a assinatura tenta depois e o pedido guardado não vai para «revisar»", () => {
  // assinatura.ts usa { sessao: true }; guardados.ts usa { emAndamento: true }
  assert.equal(passageiro(408, { sessao: true }), true);
  assert.equal(passageiro(408, { emAndamento: true }), true);
});

const erro = (status, detail = "Recusado", errors) => new ApiError(status, { type: "x", title: "t", status, detail, errors });

test("envioFalhou: passageiro e erro que não é da API tentam de novo; o resto vai para revisão com a mensagem", () => {
  for (const [status, , , , ambas] of TABELA) {
    if (status === 200) continue;
    const r = envioFalhou(erro(status));
    if (ambas) assert.deepEqual(r, { ok: false, rede: true }, `${status}`);
    else assert.deepEqual(r, { ok: false, rede: false, status, mensagem: "Recusado" }, `${status}`);
  }
  assert.deepEqual(envioFalhou(new TypeError("Failed to fetch")), { ok: false, rede: true });
  assert.deepEqual(envioFalhou(new Error("qualquer")), { ok: false, rede: true });
  assert.deepEqual(envioFalhou(undefined), { ok: false, rede: true });
});

test("envioFalhou: os erros de campo viram a mensagem", () => {
  const r = envioFalhou(erro(422, "Dados inválidos", [{ location: "body.nome", message: "Nome obrigatório" }, { location: "body.doc", message: "CPF inválido" }]));
  assert.deepEqual(r, { ok: false, rede: false, status: 422, mensagem: "Nome obrigatório CPF inválido" });
});

const resposta = (status, corpo) => new Response(corpo === undefined ? null : JSON.stringify(corpo), { status, headers: { "Content-Type": "application/problem+json" } });

test("envioDaResposta: 2xx sobe; sem opções, 409 e 401 vão para revisão (como antes); passageiro tenta de novo", async () => {
  assert.deepEqual(await envioDaResposta(resposta(200, {})), { ok: true });
  assert.deepEqual(await envioDaResposta(resposta(201, {})), { ok: true });
  for (const [status, sem] of TABELA) {
    if (status === 200) continue;
    const r = await envioDaResposta(resposta(status, { title: "Título", detail: "Detalhe" }));
    if (sem) assert.deepEqual(r, { ok: false, rede: true }, `${status}`);
    else assert.deepEqual(r, { ok: false, rede: false, status, mensagem: "Detalhe" }, `${status}`);
  }
});

test("envioDaResposta: a mensagem cai para o título e depois para «Erro N»", async () => {
  assert.deepEqual(await envioDaResposta(resposta(422, { title: "Título" })), { ok: false, rede: false, status: 422, mensagem: "Título" });
  assert.deepEqual(await envioDaResposta(resposta(422)), { ok: false, rede: false, status: 422, mensagem: "Erro 422" });
});

// telas-56: sistema mais antigo que o app (volta de versão): o campo desconhecido vira frase legível, pelas duas formas de envio.
test("campo desconhecido pelo sistema (422) sai como aviso legível", async () => {
  const problema = { title: "Unprocessable Entity", detail: "validation failed", errors: [{ location: "body.foto", message: "unexpected property" }] };
  assert.deepEqual(envioFalhou(new ApiError(422, problema)), { ok: false, rede: false, status: 422, mensagem: MSG_VERSAO });
  const crua = await envioDaResposta(new Response(JSON.stringify(problema), { status: 422, headers: { "Content-Type": "application/problem+json" } }));
  assert.equal(crua.mensagem, MSG_VERSAO);
  const outra = envioFalhou(new ApiError(422, { detail: "Recusado", errors: [{ location: "body.nota", message: "Informe o motivo." }] }));
  assert.equal(outra.mensagem, "Informe o motivo.");
});

test("TROCA-LOJA-63: 409 «loja-mudou» espera a loja do envio; nem tentativa nova com recuo nem revisão", async () => {
  const corpo = { type: "/problemas/loja-mudou", title: "Conflict", status: 409, detail: "A loja mudou." };
  const resposta = () => new Response(JSON.stringify(corpo), { status: 409, headers: { "Content-Type": "application/problem+json" } });
  assert.deepEqual(await envioDaResposta(resposta()), { ok: false, espera: true });
  assert.deepEqual(envioFalhou(await ApiError.daResposta(resposta(), corpo)), { ok: false, espera: true });
});

test("LOJA-75: «salva em outra loja» é definitiva na fila e leva o texto para a revisão", () => {
  const x = new ApiError(409, { title: "x", status: 409, type: "/problemas/salva-em-outra-loja", detail: "Esta operação já foi salva." });
  const r = envioFalhou(x);
  assert.equal(r.ok, false);
  assert.equal(r.rede, false);
  assert.match(r.mensagem, /já foi salva/);
});
