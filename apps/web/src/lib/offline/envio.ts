// DUP-86: a regra única da «falha passageira» dos envios do campo. Antes, seis cópias decidiam sozinhas se uma resposta era
// «tentar de novo» ou «precisa de revisão», e discordavam (o 408 virava «alterado» na assinatura e «revisar» no pedido guardado).
//  - 5xx, 429 (muitas chamadas) e 408 (prazo estourado, ninguém processou): sempre passageiros;
//  - 409 (o mesmo envio ainda está rodando, W-04) e 401 (a sessão ainda não voltou, não gasta tentativa): só onde quem chama pede.
import { ApiError, CABECALHO_LOJA, ehProblema, lerProblema } from "@nitrous/api-client";
import { msgErroSimples } from "../erro.ts";
import { criarArmazem, useArmazem } from "../store-externo.ts";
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

// ---------- Envio suspenso pelo sistema (SEG-77) ----------
// Três recusas não são sobre o item: somente leitura de emergência, teste do plano vencido e endereço bloqueado. Em todas a resposta é
// «aguardar e tentar de novo»: nenhuma tentativa é gasta, o item fica onde está (nunca «Para conferir»), a sessão não acaba, o que o
// aparelho guarda não é apagado e o envio volta sozinho. Regra única: fila, pedido, entregas, conferência, assinatura e renovação.

const ESPERAS_DO_SISTEMA = ["somente-leitura-emergencia", "plano-somente-leitura", "endereco-bloqueado"];
/** De quanto em quanto tempo o campo tenta de novo enquanto o envio está suspenso (o servidor guarda o bloqueio por 20 s). */
export const ESPERA_SUSPENSAO_MS = 20_000;
export const MSG_SUSPENSO = "O envio está suspenso no momento. Os dados permanecem salvos neste aparelho e serão enviados quando o acesso for restabelecido.";

const suspensao = criarArmazem(false);
export const marcarSuspensao = (sim: boolean) => suspensao.definir(sim);
export const envioSuspenso = suspensao.obter;
export const aoMudarSuspensao = suspensao.assinar;
export const useEnvioSuspenso = () => useArmazem(suspensao);

/** A recusa é uma das esperas: marca o envio como suspenso (o campo avisa) e quem chamou guarda o item como estava. */
export function ehSuspensao(e: unknown): boolean {
  if (!ESPERAS_DO_SISTEMA.some((c) => ehProblema(e, c))) return false;
  marcarSuspensao(true);
  return true;
}

// TROCA-LOJA-63: o que foi feito numa loja sobe nela, mesmo que a sessão já esteja em outra (o servidor recusa em vez de gravar errado).
/** O cabeçalho da loja do envio. Quem o põe trata a recusa: o cliente da API não abre a janela da troca de loja. */
export const daLoja = (loja: string | undefined): Record<string, string> => (loja ? { [CABECALHO_LOJA]: loja } : {});
/** A recusa «a sessão está em outra loja»: nada foi gravado; o envio espera a loja dele, sem gastar tentativa nem ir para revisão. */
export const ehLojaMudou = (e: unknown): boolean => ehProblema(e, "loja-mudou");
/** TROCA-LOJA-63B: o envio já foi salvo com outra loja. É definitivo: repetir daria a mesma recusa, então quem envia vê o texto. */
export const ehSalvaEmOutraLoja = (e: unknown): boolean => ehProblema(e, "salva-em-outra-loja");

/** O sistema é mais antigo que o app (volta de versão) e não conhece uma informação do envio: o texto para quem está no aparelho. */
export const MSG_VERSAO = "O sistema está numa versão diferente da do aplicativo e não aceitou este envio. Ele permanece salvo no aparelho: tente novamente mais tarde.";

/** A recusa é o esquema da API dizendo que não conhece um campo do corpo (o texto é o do servidor, em inglês). */
const campoDesconhecido = (status: number, errors: { message?: string }[] | undefined) => status === 422 && !!errors?.some((e) => e.message === "unexpected property");

/**
 * O `Envio` de uma chamada `api.call` que falhou (fila do campo: cliente novo, pedido, check-in). Erro que não é da API
 * (sem rede, `TypeError`) e status passageiro, inclusive 409 e 401, tentam de novo; o resto vai para «precisa de revisão».
 */
export function envioFalhou(x: unknown): Envio {
  if (!(x instanceof ApiError)) return { ok: false, rede: true };
  if (ehLojaMudou(x)) return { ok: false, espera: true };
  if (ehSuspensao(x)) return { ok: false, suspenso: true };
  if (!ehSalvaEmOutraLoja(x) && passageiro(x.status, { emAndamento: true, sessao: true })) return { ok: false, rede: true };
  if (campoDesconhecido(x.status, x.problem.errors)) return { ok: false, rede: false, status: x.status, mensagem: MSG_VERSAO };
  return { ok: false, rede: false, status: x.status, mensagem: Object.values(x.fields).join(" ") || x.message };
}

/** O `Envio` de uma resposta HTTP crua (`api.fetch` com a `Idempotency-Key`): 2xx sobe, passageiro tenta de novo, o resto vai para revisão. */
export async function envioDaResposta(res: Response): Promise<Envio> {
  if (res.ok) return { ok: true };
  const problema = await lerProblema(res);
  const erro = await ApiError.daResposta(res, problema);
  if (ehLojaMudou(erro)) return { ok: false, espera: true };
  if (ehSuspensao(erro)) return { ok: false, suspenso: true };
  if (passageiro(res.status)) return { ok: false, rede: true };
  if (campoDesconhecido(res.status, problema.errors)) return { ok: false, rede: false, status: res.status, mensagem: MSG_VERSAO };
  const { codigo } = erro;
  return { ok: false, rede: false, status: res.status, mensagem: problema.detail ?? problema.title ?? `Erro ${res.status}`, ...(codigo && { codigo }) };
}

/**
 * ROB-104: o texto para quem pediu uma rodada da fila do campo que LANÇOU (um enviador que quebra rejeita a promessa de `processar`).
 * Falha só de rede devolve `null`: a fila volta a tentar sozinha (o motor e a faixa «Sem sinal» já dizem), então não há aviso.
 */
export const msgFalhaDaSubida = (e: unknown): string | null =>
  ehErroDeRede(e) ? null : msgErroSimples(e, "Não foi possível enviar agora. Os dados salvos no aparelho foram mantidos.");

/** ROB-104: o `.catch` de quem dispara uma rodada sem esperar por ela: avisa com o `toast` da tela (exceto falha só de rede) e nunca deixa a rejeição solta. */
export const avisarFalhaDaSubida = (e: unknown, toast: (msg: string, tipo?: "erro") => void): void => {
  const m = msgFalhaDaSubida(e);
  if (m) toast(m, "erro");
};
