// As regras puras dos pedidos guardados no aparelho do Modo vendedor (VC-06): o total, quando o rascunho está pronto, a validade, o resumo da lista,
// o rótulo de cada estado e o que o aparelho apaga ou corrige ao abrir. Sem React, sem IndexedDB e sem `session`, para carregar no Node (teste de
// unidade, TEST-94). Saíram de `guardados.ts` sem mudar nada (só `destinoNoCarregar`, tirada do laço do `carregar`); `guardados.ts` as reexporta,
// então nenhum import de fora mudou.
import type { RascunhoCampo } from "./carrinho";
import { subCampo, VALIDADE_RASCUNHO_DIAS } from "./carrinho-calculo";
import { assinaturaAlterada, assinaturaValida } from "./assinatura-regras";
import { pendencia, totalComDesconto } from "./passos";
import { brl } from "../../lib/format";
import type { Resultado } from "./guardados";

const DIA = 86_400_000;
/** Faltando tantos dias (ou menos) para vencer, a lista avisa «some em até N dias». */
export const AVISO_DIAS = 7;
/** Quem já subiu ao sistema fica no histórico do aparelho por este tempo (L8). */
export const HISTORICO_DIAS = 30;

/** O que o cliente paga: linhas com desconto e promoção menos o desconto geral. */
export const totalDe = (r: Pick<RascunhoCampo, "linhas" | "desconto" | "desconto_tipo">) => totalComDesconto(r.linhas.reduce((t, l) => t + subCampo(l), 0), r.desconto, r.desconto_tipo);

/** campo-54: a promoção acabou (ou começou) entre a venda mostrada ao cliente e o envio. */
export const textoTotalMudou = (antes: number, agora: number) => `A promoção mudou: o total passou de ${brl(antes)} para ${brl(agora)}. Confirme com o cliente antes de enviar.`;

/** Pronto para enviar: cliente, produtos e pagamento confirmado. */
export const ehPronto = (r: Pick<RascunhoCampo, "cliente" | "linhas" | "pagamento">) => pendencia(r).chave === "revisar";

export type Validade = {
  assinado: boolean;
  /** Dias que faltam para sumir (`null` se nunca some). */
  dias: number | null;
  vencido: boolean;
  /** Entrou na janela do aviso. */
  aviso: boolean;
};

/**
 * Validade (§17.8): rascunho **assinado nunca some sozinho**; o sem assinatura some depois de 30 dias sem ser mexido, com aviso
 * nos últimos 7. Conta pela hora do aparelho (a hora do servidor entra com o modo offline, VC-08).
 */
export function validade(r: Pick<RascunhoCampo, "assinatura" | "mexido_em" | "linhas" | "cliente" | "pagamento" | "desconto" | "desconto_tipo" | "observacoes">, agora = Date.now()): Validade {
  // só a assinatura que ainda vale segura o rascunho: com o pedido alterado ela pede refazer, e o relógio volta a correr
  if (assinaturaValida(r)) return { assinado: true, dias: null, vencido: false, aviso: false };
  const dias = Math.ceil(VALIDADE_RASCUNHO_DIAS - (agora - new Date(r.mexido_em).getTime()) / DIA);
  return { assinado: false, dias, vencido: dias <= 0, aviso: dias <= AVISO_DIAS };
}

export const textoDias = (dias: number) => (dias <= 1 ? "1 dia" : `${dias} dias`);

export type ResumoLista = {
  prontos: RascunhoCampo[];
  totalProntos: number;
  /** Assinados que ainda não subiram (vermelho na lista). */
  assinadosPendentes: number;
  /** Sem assinatura, perto de sumir: quantos e em quantos dias o primeiro. */
  somem: { n: number; dias: number } | null;
};

export function resumirLista(rascunhos: RascunhoCampo[], agora = Date.now()): ResumoLista {
  const prontos = rascunhos.filter((r) => r.estado === "pronto");
  const vencendo = rascunhos.filter((r) => r.estado !== "enviando" && r.estado !== "na_fila").map((r) => validade(r, agora)).filter((v) => v.aviso && !v.vencido);
  return {
    prontos,
    totalProntos: prontos.reduce((t, r) => t + totalDe(r), 0),
    assinadosPendentes: rascunhos.filter((r) => assinaturaValida(r)).length,
    somem: vencendo.length ? { n: vencendo.length, dias: Math.min(...vencendo.map((v) => v.dias ?? 0)) } : null,
  };
}

/** Rótulo curto do estado na lista (o que falta, quando ainda não está pronto). */
export function rotuloEstado(r: RascunhoCampo): { texto: string; tom: "ok" | "aviso" | "erro" | "neutro" } {
  switch (r.estado) {
    case "enviado":
      return { texto: "No sistema", tom: "ok" };
    case "enviando":
      return { texto: "Enviando…", tom: "neutro" };
    case "na_fila":
      return { texto: "Na fila", tom: "aviso" };
    case "precisa_revisao":
      return { texto: "Para conferir", tom: "erro" };
  }
  if (!ehPronto(r)) return { texto: "Montado", tom: "neutro" };
  if (assinaturaAlterada(r)) return { texto: "Assinar de novo", tom: "aviso" };
  return assinaturaValida(r) ? { texto: "Assinado", tom: "ok" } : { texto: "Pronto", tom: "ok" };
}

/** Os pontos que o sistema devolveu, um por linha de texto. */
export const pontosDe = (r: Extract<Resultado, { tipo: "revisar" }>) => (Object.keys(r.campos).length ? Object.values(r.campos) : [r.mensagem]);

/** Quem subiu e a assinatura foi recusada porque o orçamento mudou: o cliente precisa assinar de novo o documento de agora. */
export const precisaAssinarDeNovo = (r: RascunhoCampo) => r.estado === "enviado" && !!r.pedido_id && !!r.assinatura?.conflito;

/** O que fazer com um rascunho guardado quando a lista abre. */
type DestinoNoCarregar = "apagar" | "voltar_a_pronto" | "manter";

/**
 * O que o aparelho faz com cada rascunho ao abrir a lista: apaga o «enviado» há mais de `HISTORICO_DIAS` e o sem assinatura vencido (nunca o
 * «enviando» nem o «na_fila»); o «enviando» sem envio em curso (`emCurso` falso: o app fechou no meio) volta a «pronto», porque o reenvio repete a mesma chave.
 */
export function destinoNoCarregar(r: RascunhoCampo, agora: number, emCurso: boolean): DestinoNoCarregar {
  const velho = r.estado === "enviado" ? agora - Date.parse(r.enviado_em ?? r.mexido_em) > HISTORICO_DIAS * DIA : r.estado !== "enviando" && r.estado !== "na_fila" && validade(r, agora).vencido;
  if (velho) return "apagar";
  return r.estado === "enviando" && !emCurso ? "voltar_a_pronto" : "manter";
}
