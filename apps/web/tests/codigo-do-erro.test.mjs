import assert from "node:assert/strict";
import test from "node:test";
import { ApiError, codigoDoTexto } from "@nitrous/api-client";
import { tagDoPedido } from "../src/lib/observabilidade/pedido.ts";

const falha = (status, detail, id) => ApiError.daResposta(new Response(JSON.stringify({ detail, request_id: id }), { status }));

test("a tag do Sentry leva só um id de requisição com o formato da API", async () => {
  assert.deepEqual(tagDoPedido(await falha(500, "Erro interno.", "req-1.a_B")), { request_id: "req-1.a_B" });
  assert.deepEqual(tagDoPedido(await falha(422, "CNPJ inválido.", "req-2")), {});
  assert.deepEqual(tagDoPedido({ requestId: "maria@nitrous.test" }), {});
  assert.deepEqual(tagDoPedido({ requestId: "a".repeat(65) }), {});
  assert.deepEqual(tagDoPedido(new TypeError("x")), {});
  assert.deepEqual(tagDoPedido(undefined), {});
});

test("o aviso acha o código pelo texto do erro, só dos inesperados e recentes", async () => {
  await falha(500, "Falha ao gravar.", "cod-500-a");
  await falha(500, "Falha ao gravar.", "cod-500-b");
  await falha(422, "Nome obrigatório.", "cod-422");
  assert.equal(codigoDoTexto("Falha ao gravar."), "cod-500-b");
  assert.equal(codigoDoTexto("Falha ao gravar. Confira a lista antes de repetir."), "cod-500-b");
  assert.equal(codigoDoTexto("Nome obrigatório."), undefined);
  assert.equal(codigoDoTexto("Não foi possível salvar."), undefined);
  assert.equal(codigoDoTexto("Falha ao gravar.", Date.now() + 31_000), undefined);
});
