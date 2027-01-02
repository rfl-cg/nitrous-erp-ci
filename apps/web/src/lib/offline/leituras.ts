// Leituras pequenas do campo que precisam existir sem sinal (VC-08): formas de pagamento e as regras do vendedor (teto de desconto).
// Online a tela pergunta ao servidor e guarda a resposta; sem rede (e só sem rede) devolve a última guardada. Erros da API sobem como sempre.
// As tabelas de preço e a visibilidade de estoque já viajam no catálogo (cada item traz o preço em cada tabela da loja; o servidor aplica a
// regra de estoque do vendedor no delta), então não há leitura própria para elas.
import type { Schemas } from "@nitrous/api-client";
import { api } from "../session";
import { colecao, type Escopo, type NomeColecao } from "./armazem";
import { ehErroDeRede, falhouUmRecurso, marcarOk } from "./rede";

type Guardado<T> = { valor: T; em: string };

/**
 * Busca no servidor e guarda; se a rede falhar, devolve o que estava guardado (ou a falha, se nada estava). `doAparelho` marca o
 * valor guardado, para a tela dizer de quando ele é.
 */
export async function comCache<T>(e: Escopo, nome: string, buscar: () => Promise<T>, onde: NomeColecao = "meta", doAparelho?: (valor: T, em: string) => T): Promise<T> {
  const c = colecao<Guardado<T>>(onde, e);
  try {
    const valor = await buscar();
    marcarOk();
    void c.gravar(`leitura:${nome}`, { valor, em: new Date().toISOString() });
    return valor;
  } catch (x) {
    if (!ehErroDeRede(x)) throw x;
    void falhouUmRecurso();
    const g = await c.ler(`leitura:${nome}`);
    if (!g) throw x;
    return doAparelho ? doAparelho(g.valor, g.em) : g.valor;
  }
}

/** Só o que está no aparelho, sem perguntar ao servidor (ex.: a rota baixada, para a ficha do cliente sem sinal). */
export const lerGuardado = async <T>(e: Escopo, nome: string): Promise<T | undefined> => (await colecao<Guardado<T>>("meta", e).ler(`leitura:${nome}`))?.valor;

export const lerFormas = (e: Escopo) => comCache<Schemas["FormaPagamento"][]>(e, "formas", () => api.call(api.client.GET("/formas-pagamento")), "formas_pagamento");
export const lerRegras = (e: Escopo) => comCache<Schemas["RegrasCampo"]>(e, "regras", () => api.call(api.client.GET("/campo/regras")));

/** Condições de pagamento ativas, os prazos prontos do pedido no celular (CEL-05). */
export const lerCondicoes = (e: Escopo) => comCache<Schemas["CondicaoPagamento"][]>(e, "condicoes", () => api.call(api.client.GET("/financeiro/condicoes-pagamento", { params: { query: { ativas: true } } })));

/** Aquece o que o aparelho precisa sem sinal, mesmo que o vendedor nunca tenha aberto a tela online. */
export async function aquecerLeituras(e: Escopo): Promise<void> {
  await Promise.allSettled([lerFormas(e), lerRegras(e), lerCondicoes(e)]);
}
