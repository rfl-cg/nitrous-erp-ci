import assert from "node:assert/strict";
import test from "node:test";
import { ApiError, codigoDoErroLido } from "@nitrous/api-client";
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

test("o código vai com o erro lido na mesma volta, uma vez só, sem casar texto", async () => {
  const a = await falha(500, "Erro", "cod-a");
  const b = await falha(500, "Erro", "cod-b"); // mesma mensagem: o código é o do erro lido, não o mais novo
  const regra = await falha(422, "Erro", "cod-422");
  assert.equal(codigoDoErroLido(), undefined); // criar o erro não basta
  assert.equal(a.message, "Erro");
  assert.equal(codigoDoErroLido(), "cod-a");
  assert.equal(codigoDoErroLido(), undefined);
  assert.equal(regra.message, "Erro");
  assert.equal(codigoDoErroLido(), undefined);
  assert.equal(b.message, "Erro");
  await null; // outra volta: um aviso sem relação não herda o código
  assert.equal(codigoDoErroLido(), undefined);
});
