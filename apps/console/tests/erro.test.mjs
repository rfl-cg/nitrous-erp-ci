import assert from "node:assert/strict";
import test from "node:test";

import { lerRetryAfter } from "@nitrous/api-client/src/retry-after.ts";
import { ApiError, msgErro, ServidorIndisponivel } from "../src/api.ts";

// DUP-106: o console usa o ApiError do pacote (`ApiError.daResposta`) no lugar da cópia própria (`lerErro`). A cópia antiga fica aqui
// para provar que a pessoa vê a mesma mensagem e que status, código e Retry-After não mudaram.
async function lerErroAntigo(res) {
  const p = await res.json().catch(() => null);
  const codigo = p?.type?.startsWith("/problemas/") ? p.type.slice("/problemas/".length) : "";
  const campo = p?.errors?.find((e) => e.message)?.message;
  const erro = { status: res.status, message: campo || p?.detail || p?.title || "Não foi possível concluir a operação. Tente novamente.", codigo, retryAfterS: undefined };
  const retryAfter = res.headers.get("Retry-After");
  if (retryAfter?.trim()) {
    const espera = lerRetryAfter(retryAfter, { padrao: -1 });
    if (espera >= 0) erro.retryAfterS = espera;
  }
  return erro;
}

const resposta = (status, corpo, headers = {}) => () =>
  new Response(corpo === undefined ? null : JSON.stringify(corpo), { status, headers: { "Content-Type": "application/problem+json", ...headers } });

const casos = {
  "422 com errors": resposta(422, { title: "Unprocessable Entity", detail: "validação", errors: [{ location: "body.nome" }, { location: "body.cnpj", message: "CNPJ inválido." }] }),
  "409 com detail": resposta(409, { type: "/problemas/duas-etapas-necessaria", title: "Conflict", detail: "Ligue a verificação em duas etapas." }),
  "500 sem corpo": resposta(500, undefined),
  "429 com Retry-After": resposta(429, { title: "Too Many Requests" }, { "Retry-After": "30" }),
  "503 só com title e Retry-After ilegível": resposta(503, { title: "Service Unavailable" }, { "Retry-After": "lixo" }),
};

for (const [nome, res] of Object.entries(casos)) {
  test(`ApiError.daResposta dá o mesmo que a cópia antiga: ${nome}`, async () => {
    const antigo = await lerErroAntigo(res());
    const novo = await ApiError.daResposta(res());
    assert.ok(novo instanceof ApiError);
    assert.equal(msgErro(novo, "padrão"), antigo.message);
    assert.equal(novo.status, antigo.status);
    assert.equal(novo.codigo, antigo.codigo);
    assert.equal(novo.retryAfterS, antigo.retryAfterS);
  });
}

test("msgErro: servidor indisponível mostra a própria mensagem; erro qualquer vira o padrão", () => {
  const s = new ServidorIndisponivel(2, true);
  assert.equal(msgErro(s, "padrão"), s.message);
  assert.equal(msgErro(new Error("x"), "padrão"), "padrão");
  assert.equal(msgErro(undefined, "padrão"), "padrão");
});
