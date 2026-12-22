import assert from "node:assert/strict";
import test from "node:test";
import { ApiError } from "@nitrous/api-client";
import { QueryClient, QueryObserver } from "@tanstack/react-query";

// TEST-22: o predicado `retry` das consultas. Queda de rede tenta 1 vez; resposta da API não tenta. Sem mudança de comportamento.
Object.defineProperty(globalThis, "navigator", { value: { onLine: true }, configurable: true });
import { SO_AVISA, tentarConsultaDeNovo } from "../src/lib/query-client.ts";

const apiErro = (status) => new ApiError(status, { type: "x", title: "t", status, detail: "d" });
const rede = new TypeError("Failed to fetch");

test("queda de rede: tenta na 1ª falha (n=0) e não na 2ª (n=1)", () => {
  assert.equal(tentarConsultaDeNovo(0, rede), true);
  assert.equal(tentarConsultaDeNovo(1, rede), false);
});

test("resposta da API nunca tenta de novo (401, 404, 422, 500), na 1ª falha", () => {
  for (const s of [401, 404, 422, 500]) assert.equal(tentarConsultaDeNovo(0, apiErro(s)), false, String(s));
});

test("erro sem status (Error comum) tenta na 1ª falha e não na 2ª", () => {
  assert.equal(tentarConsultaDeNovo(0, new Error("x")), true);
  assert.equal(tentarConsultaDeNovo(1, new Error("x")), false);
});

test("null e undefined sem status: tentam na 1ª falha", () => {
  assert.equal(tentarConsultaDeNovo(0, null), true);
  assert.equal(tentarConsultaDeNovo(0, undefined), true);
});

test("objeto com `status` que não é ApiError não conta como resposta da API (tenta)", () => {
  assert.equal(tentarConsultaDeNovo(0, { status: 500 }), true);
});

test("o aviso de opções (SO_AVISA) observa a consulta que falhou sem refazer a leitura; a tela, ao montar, refaz", async () => {
  const cliente = new QueryClient();
  let leituras = 0;
  const consulta = { queryKey: ["opcoes"], queryFn: async () => { leituras++; throw apiErro(500); }, retry: false };
  await cliente.prefetchQuery(consulta);
  assert.equal(leituras, 1);

  const soltarAviso = new QueryObserver(cliente, { ...consulta, ...SO_AVISA }).subscribe(() => {});
  assert.equal(leituras, 1);
  assert.equal(cliente.getQueryState(consulta.queryKey).status, "error");

  const soltarTela = new QueryObserver(cliente, consulta).subscribe(() => {});
  assert.equal(leituras, 2);
  soltarTela();
  soltarAviso();
  cliente.clear();
});
