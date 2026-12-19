import assert from "node:assert/strict";
import test from "node:test";
import { ApiError } from "@nitrous/api-client";
import { ehErroDeRede } from "../src/lib/offline/rede.ts";

// No navegador `navigator.onLine` é verdadeiro com internet ruim; o Node não o define.
Object.defineProperty(globalThis, "navigator", { value: { onLine: true }, configurable: true });

// S-07 × offline: a renovação da sessão usa AbortSignal.timeout; o estouro do prazo é «sem sinal», não «sessão recusada».
test("ehErroDeRede: fetch que nem chegou, prazo estourado e abortado são rede; resposta da API não é", async () => {
  assert.equal(ehErroDeRede(new TypeError("Failed to fetch")), true);
  assert.equal(ehErroDeRede(new DOMException("The operation timed out.", "TimeoutError")), true);
  assert.equal(ehErroDeRede(new DOMException("This operation was aborted", "AbortError")), true);
  const r = await fetch("data:,", { signal: AbortSignal.abort() }).catch((e) => e);
  assert.equal(ehErroDeRede(r), true, "o erro real de um fetch abortado");
  assert.equal(ehErroDeRede(new ApiError(401, { title: "Sessão expirada" })), false);
  assert.equal(ehErroDeRede(new Error("outro")), false);
});
