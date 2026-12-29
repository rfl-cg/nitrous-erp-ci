// As regras puras dos pedidos guardados no aparelho do Modo vendedor (VC-06): o total, quando o rascunho está pronto, a validade, o resumo da lista,
// o rótulo de cada estado e o que o aparelho apaga ou corrige ao abrir. Sem React, sem IndexedDB e sem `session`, para carregar no Node (teste de
// unidade, TEST-94). Saíram de `guardados.ts` sem mudar nada (só `destinoNoCarregar`, tirada do laço do `carregar`); `guardados.ts` as reexporta,
// então nenhum import de fora mudou.
import type { RascunhoCampo } from "./carrinho";
import { subCampo, VALIDADE_RASCUNHO_DIAS } from "./carrinho-calculo";
import { assinaturaAlterada, assinaturaValida } from "./assinatura-regras";
import { conteudoDoRascunho, descontoDoCupom, pagamentoResumo, pendencia, totalDoPedido } from "./passos";
import { brl } from "../../lib/format";
import { arred, comUnidade, parseNum, virgula } from "../../lib/numeros";
import { diaISO } from "../../lib/datas";
import { palavrasDe } from "./busca";
import { casaCliente } from "./cliente-busca";
import type { Resultado } from "./guardados";

const DIA = 86_400_000;
/** Faltando tantos dias (ou menos) para vencer, a lista avisa «some em até N dias». */
export const AVISO_DIAS = 7;
/** Quem já subiu ao sistema fica no histórico do aparelho por este tempo (L8). */
export const HISTORICO_DIAS = 30;

/** O que o cliente paga: linhas com desconto e promoção menos o desconto geral. */
export const totalDe = totalDoPedido;

/** campo-54: a promoção acabou (ou começou) entre a venda mostrada ao cliente e o envio. */
export const textoTotalMudou = (antes: number, agora: number) => `A promoção foi alterada: o total passou de ${brl(antes)} para ${brl(agora)}. Confirme com o cliente antes de enviar.`;

/** campo-54: o sistema cobraria outro total do que o pedido mostra (preço de tabela ou regra que mudou depois do rascunho). */
export const textoTotalSistema = (mostrado: number, sistema: number) => `O sistema calcula ${brl(sistema)} para este pedido, e ele mostra ${brl(mostrado)}. Confirme o valor com o cliente antes de enviar.`;

/**
 * campo-54: a cópia que o cliente recebe de um pedido que ainda não subiu. Só o que ele paga: nunca custo, margem nem as
 * observações (podem ser anotação interna). Tudo vem do rascunho guardado, então sai também sem sinal.
 */
export function textoCopiaRascunho(r: Pick<RascunhoCampo, "cliente" | "linhas" | "pagamento" | "desconto" | "desconto_tipo" | "frete" | "cupom" | "cupom_calculo">, loja: string) {
  const itens = r.linhas.map((l) => {
    const qtd = parseNum(l.quantidade) || 0;
    const unit = parseNum(l.valor_unit) || 0;
    const cheio = arred(qtd * unit);
    const paga = subCampo(l);
    const de = paga < cheio ? ` (de ${brl(cheio)})` : "";
    const promo = l.promo ? ` · ${l.promo.origem}` : "";
    return `${l.variacao ? `${l.nome} ${l.variacao}` : l.nome}: quantidade ${comUnidade(virgula(String(qtd)), l.unidade)}, preço ${brl(unit)}, total ${brl(paga)}${de}${promo}`;
  });
  const total = totalDe(r);
  const cupom = descontoDoCupom(r);
  const frete = parseNum(r.frete) || 0;
  const geral = arred(r.linhas.reduce((t, l) => t + subCampo(l), 0) - cupom - (total - frete));
  return [
    "Rascunho de pedido, ainda não confirmado",
    loja,
    r.cliente ? `Cliente: ${r.cliente.nome}` : "",
    "",
    ...itens,
    "",
    ...(cupom > 0 ? [`Cupom ${r.cupom}: desconto de ${brl(cupom)}`] : []),
    ...(geral > 0 ? [`Desconto no pedido: ${brl(geral)}`] : []),
    ...(frete > 0 ? [`Frete: ${brl(frete)}`] : []),
    `Total: ${brl(total)}`,
    r.pagamento?.confirmado ? `Pagamento: ${pagamentoResumo(r.pagamento)}` : "",
    "",
    "Valores e disponibilidade serão confirmados quando o pedido for registrado.",
  ]
    .filter((t, i, a) => t !== "" || a[i - 1] !== "")
    .join("\n");
}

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

/** Os filtros da lista de rascunhos (campo-54). */
export const FILTROS_RASCUNHO = [
  ["todos", "Todos"],
  ["prontos", "Prontos"],
  ["faltando", "Com pendência"],
  ["conferir", "Pendente de conferência"],
  ["assinados", "Assinados"],
  ["fila", "Na fila"],
] as const;
export type FiltroRascunho = (typeof FILTROS_RASCUNHO)[number][0];

export function casaFiltro(r: RascunhoCampo, f: FiltroRascunho) {
  switch (f) {
    case "prontos":
      return r.estado === "pronto";
    case "faltando":
      return r.estado === "rascunho" && !ehPronto(r);
    case "conferir":
      return r.estado === "precisa_revisao";
    case "assinados":
      return assinaturaValida(r);
    case "fila":
      return r.estado === "na_fila";
  }
  return true;
}

/** Os rascunhos que a busca pelo cliente e o filtro deixam ver, na mesma ordem. */
export const filtrarRascunhos = (rs: RascunhoCampo[], termo: string, f: FiltroRascunho) => {
  const palavras = palavrasDe(termo);
  return rs.filter((r) => casaFiltro(r, f) && (!palavras.length || (!!r.cliente && casaCliente(r.cliente, termo))));
};

/** A lista (já do mais novo ao mais antigo) partida por dia do último toque, no fuso do aparelho. */
export function porDia(rs: RascunhoCampo[]) {
  const dias: { dia: string; itens: RascunhoCampo[] }[] = [];
  for (const r of rs) {
    const dia = diaISO(r.mexido_em, null);
    if (dias.at(-1)?.dia !== dia) dias.push({ dia, itens: [] });
    dias[dias.length - 1].itens.push(r);
  }
  return dias;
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
      return { texto: "Pendente de conferência", tom: "erro" };
  }
  if (!ehPronto(r)) return { texto: "Montado", tom: "neutro" };
  if (assinaturaAlterada(r)) return { texto: "Assinar novamente", tom: "aviso" };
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

// ---------- O pedido da fila e o que a pessoa fez enquanto ele subia ----------

/** VU-30: tirar da fila para corrigir é o vendedor desfazendo o envio, e a confirmação sai junto. O recusado pelo sistema mantém a dele. */
export const paraCorrigir = (r: RascunhoCampo): RascunhoCampo => (r.estado === "na_fila" ? { ...r, confirmado_em: undefined } : r);

/** VU-30: anota quando o vendedor confirmou o pedido (enviar ou pôr na fila), só na primeira vez: a repetição conta no mesmo dia. */
export const confirmado = (r: RascunhoCampo, agora = new Date().toISOString()): RascunhoCampo => (r.confirmado_em ? r : { ...r, confirmado_em: agora });

/** O guardado ainda é o pedido que foi lido? Descartado, corrigido ou mexido: não. O estado não conta. */
export const mesmoPedido = (atual: RascunhoCampo | undefined, lido: RascunhoCampo): boolean =>
  !!atual && atual.mexido_em === lido.mexido_em && conteudoDoRascunho(atual) === conteudoDoRascunho(lido);

/** O mesmo pedido e no mesmo estado em que foi lido (quem ia mandá-lo: «Na fila» na fila, «Pronto» no lote). */
export const mesmaVersao = (atual: RascunhoCampo | undefined, lido: RascunhoCampo): boolean => mesmoPedido(atual, lido) && atual!.estado === lido.estado;

/** Onde a falha de um envio atrasado ainda pode ser gravada: no mesmo pedido, que não subiu nem foi para a fila por outro caminho. */
export const aceitaFalha = (atual: RascunhoCampo | undefined, lido: RascunhoCampo): boolean => mesmoPedido(atual, lido) && atual!.estado !== "enviado" && atual!.estado !== "na_fila";

export const textoJaTinhaSaido = (numero: number | null | undefined, documento?: "venda") =>
  `Este pedido foi descartado ou alterado durante o envio: está no sistema como ${documento === "venda" ? "venda" : "orçamento"} nº ${numero ?? ""}. Descartar ou corrigir neste aparelho não altera o que foi enviado: confira no sistema.`;

/**
 * O envio deu certo: o que gravar no aparelho. `enviado` é o rascunho já como «No sistema».
 * A mesma versão: grava. Descartado (ou levado para correção): o pedido volta como «No sistema», com o aviso. Corrigido e guardado de novo:
 * o conteúdo novo fica como está e ganha o aviso; se a correção já subiu por outro caminho, não se mexe.
 */
export function depoisDoEnvio(atual: RascunhoCampo | undefined, lido: RascunhoCampo, enviado: RascunhoCampo): { grava: RascunhoCampo | null; aviso?: string } {
  if (atual?.estado === "enviado") return { grava: null };
  if (mesmoPedido(atual, lido)) return { grava: enviado };
  const aviso = textoJaTinhaSaido(enviado.numero, enviado.documento);
  if (!atual) return { grava: { ...enviado, aviso_envio: [aviso, enviado.aviso_envio].filter(Boolean).join(" ") }, aviso };
  return { grava: { ...atual, aviso }, aviso };
}
