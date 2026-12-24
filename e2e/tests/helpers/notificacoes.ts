import { expect, type APIRequestContext } from "@playwright/test";
import { cadastrarConfirmado } from "./confirmacao-email";
import { SENHA } from "./empresa";
import { API_BASE as base } from "./ambiente";

// Preparo comum dos E2E do sino (W-02) e das preferências de e-mail (NOT-04): empresa, aviso real por saída de estoque e login.

export { SENHA };
export { base };

export type Ctx = { request: APIRequestContext; h: { Authorization: string }; loja: string; unidade: string };

export async function empresa(request: APIRequestContext, nome: string, email: string): Promise<Ctx> {
  const r = await cadastrarConfirmado(request, base + "/v1/auth/cadastro?modo=token", { data: { empresa: nome, nome: "Dona Notificações", email, senha: SENHA } });
  expect(r.ok(), await r.text()).toBeTruthy();
  return ctxDe(request, { Authorization: `Bearer ${(await r.json()).access_token as string}` });
}

/** Contexto de uma empresa já logada (`h` é o `Authorization`): a primeira loja e a primeira unidade, para `cruzaMinimo`. */
export async function ctxDe(request: APIRequestContext, h: { Authorization: string }): Promise<Ctx> {
  const [lojas, unidades] = await Promise.all([request.get(base + "/v1/lojas", { headers: h }), request.get(base + "/v1/unidades", { headers: h })]);
  return { request, h, loja: (await lojas.json())[0].id, unidade: (await unidades.json())[0].id };
}

/** Cria um produto com mínimo 5 e saldo 10 e dá uma saída de 6: o saldo cruza o mínimo e o evento é publicado. */
export async function cruzaMinimo(c: Ctx, nome: string): Promise<string> {
  const p = await c.request.post(base + "/v1/produtos", {
    headers: c.h,
    data: { nome, unidade_id: c.unidade, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: c.loja, minimo: "5", maximo: "100", atual: "10" }] },
  });
  expect(p.ok(), await p.text()).toBeTruthy();
  const id = (await p.json()).id as string;
  const a = await c.request.post(base + "/v1/ajustes-estoque", { headers: c.h, data: { tipo: "saida", itens: [{ item_id: id, quantidade: "6" }] } });
  expect(a.ok(), await a.text()).toBeTruthy();
  return id;
}

export async function naoLidas(c: Ctx): Promise<number> {
  const r = await c.request.get(base + "/v1/notificacoes/nao-lidas", { headers: c.h });
  return (await r.json()).nao_lidas as number;
}

/** Espera o despachante (em segundo plano) entregar os avisos. */
export const esperaAvisos = (c: Ctx, n: number) => expect.poll(() => naoLidas(c), { timeout: 40_000, intervals: [500, 1000] }).toBe(n);
