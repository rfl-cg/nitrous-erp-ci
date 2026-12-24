// DUP-86: a regra única da «falha passageira» dos envios do campo. Antes, seis cópias decidiam sozinhas se uma resposta era
// «tentar de novo» ou «precisa de revisão», e discordavam (o 408 virava «alterado» na assinatura e «revisar» no pedido guardado).
//  - 5xx, 429 (muitas chamadas) e 408 (prazo estourado, ninguém processou): sempre passageiros;
//  - 409 (o mesmo envio ainda está rodando, W-04) e 401 (a sessão ainda não voltou, não gasta tentativa): só onde quem chama pede.
import { ApiError, lerProblema } from "@nitrous/api-client";
import { msgErroSimples } from "../erro.ts";
import type { Envio } from "./fila";
import { ehErroDeRede } from "./rede.ts";

export type OpcoesPassageiro = {
  /** 409 = o mesmo envio (mesma `Idempotency-Key`) ainda está em processamento: esperar e tentar de novo. */
  emAndamento?: boolean;
  /** 401 = a sessão ainda não voltou: tentar de novo quando voltar. */
  sessao?: boolean;
};

/** A resposta com este status vale «tentar de novo depois» (e nunca «o servidor recusou»). */
export const passageiro = (status: number, o: OpcoesPassageiro = {}): boolean =>
  status >= 500 || status === 429 || status === 408 || (status === 409 && !!o.emAndamento) || (status === 401 && !!o.sessao);

/** O sistema é mais antigo que o app (volta de versão) e não conhece uma informação do envio: o texto para quem está no aparelho. */
export const MSG_VERSAO = "O sistema está numa versão diferente da do aplicativo e não aceitou este envio. Ele continua guardado no aparelho: tente de novo mais tarde.";

/** A recusa é o esquema da API dizendo que não conhece um campo do corpo (o texto é o do servidor, em inglês). */
const campoDesconhecido = (status: number, errors: { message?: string }[] | undefined) => status === 422 && !!errors?.some((e) => e.message === "unexpected property");

/**
 * O `Envio` de uma chamada `api.call` que falhou (fila do campo: cliente novo, pedido, check-in). Erro que não é da API
 * (sem rede, `TypeError`) e status passageiro, inclusive 409 e 401, tentam de novo; o resto vai para «precisa de revisão».
 */
export function envioFalhou(x: unknown): Envio {
  if (!(x instanceof ApiError)) return { ok: false, rede: true };
  if (passageiro(x.status, { emAndamento: true, sessao: true })) return { ok: false, rede: true };
  if (campoDesconhecido(x.status, x.problem.errors)) return { ok: false, rede: false, status: x.status, mensagem: MSG_VERSAO };
  return { ok: false, rede: false, status: x.status, mensagem: Object.values(x.fields).join(" ") || x.message };
}

/** O `Envio` de uma resposta HTTP crua (`api.fetch` com a `Idempotency-Key`): 2xx sobe, passageiro tenta de novo, o resto vai para revisão. */
export async function envioDaResposta(res: Response): Promise<Envio> {
  if (res.ok) return { ok: true };
  const problema = await lerProblema(res);
  if (passageiro(res.status)) return { ok: false, rede: true };
  if (campoDesconhecido(res.status, problema.errors)) return { ok: false, rede: false, status: res.status, mensagem: MSG_VERSAO };
  const codigo = problema.type?.startsWith("/problemas/") ? { codigo: problema.type.slice("/problemas/".length) } : undefined;
  return { ok: false, rede: false, status: res.status, mensagem: problema.detail ?? problema.title ?? `Erro ${res.status}`, ...codigo };
}

/**
 * ROB-104: o texto para quem pediu uma rodada da fila do campo que LANÇOU (um enviador que quebra rejeita a promessa de `processar`).
 * Falha só de rede devolve `null`: a fila volta a tentar sozinha (o motor e a faixa «Sem sinal» já dizem), então não há aviso.
 */
export const msgFalhaDaSubida = (e: unknown): string | null =>
  ehErroDeRede(e) ? null : msgErroSimples(e, "Não foi possível enviar agora. O que está guardado no aparelho continua lá.");

/** ROB-104: o `.catch` de quem dispara uma rodada sem esperar por ela: avisa com o `toast` da tela (exceto falha só de rede) e nunca deixa a rejeição solta. */
export const avisarFalhaDaSubida = (e: unknown, toast: (msg: string, tipo?: "erro") => void): void => {
  const m = msgFalhaDaSubida(e);
  if (m) toast(m, "erro");
};
