// Pedido em andamento do Modo vendedor: uma loja pequena em memória + IndexedDB, uma por pessoa e loja (plano §4.3 e §5.1).
// Sobrevive a sair da tela, recarregar e fechar o app. Guarda as linhas, o cliente, o pagamento e as «mais opções» (VC-04); a assinatura (VC-07) acompanha o pedido e é conferida por hash.
import { useCallback, useEffect, useMemo } from "react";
import { criarArmazem, useArmazem } from "../../lib/store-externo";
import { useMe } from "../../lib/session";
import { adicionarLinha, type Linha } from "../vendas/blocos";
import { hojeISO } from "../../lib/datas";
import { useRegrasCampo } from "./regras";
import { descontoDoCupom, totalDoPedido } from "./passos";
import { apagarLocal, gravarLocal, lerLocal } from "../../lib/offline/armazem";
import { exigirGravado } from "../../lib/offline/armazem-erro";
import { criarGravadorDoRascunho } from "./carrinho-gravacao";
import type { ClienteCampo } from "./cliente";
import { assinaturaNoCliente } from "./assinatura-regras";
import type { PagamentoCampo } from "./passos";
import type { Repeticao } from "./repetir-regras";
import { novoId } from "../../lib/id";
import { arred, parseNum } from "../../lib/numeros";
import { chaveDoPreco, comPrecoResolvido, comPromocoes, idadeH, linhaDoItem, parado, semLotesDesatualizados, semPrecoVencido, subCampo, VALIDADE_RASCUNHO_DIAS, type Item, type LinhaCampo, type OpcoesAdicionar } from "./carrinho-calculo";

// TEST-91: as contas puras moram em `carrinho-calculo.ts` (carregam no Node, sem React nem IndexedDB); daqui saem as mesmas exportações de sempre.
export { comPromocoes, linhaDoItem, parado, precoPadrao, subCampo, valorDaEmbalagem, VALIDADE_CARRINHO_H, VALIDADE_RASCUNHO_DIAS, type LinhaCampo, type OpcoesAdicionar, type PromoDaLinha, type RegrasPromo } from "./carrinho-calculo";

/**
 * `rascunho` = ainda montando; `pronto` = cliente, itens e pagamento confirmado; os demais vêm do envio (VC-06).
 * `na_fila` (VC-08) = «Enviar ao sistema» sem sinal: o pedido espera na fila de envio e sobe sozinho quando o sinal voltar.
 */
export type EstadoRascunho = "rascunho" | "pronto" | "enviando" | "na_fila" | "enviado" | "precisa_revisao";

/** Um preço que mudou no sistema entre a venda feita sem sinal e o envio (VC-08): «preço mudou de X para Y». */
export type MudancaPreco = { item_id: string; variacao: string; nome: string; de: string; para: string; tabela_id: string };

/**
 * Assinatura na tela (VC-07): quem tem uma, e ela ainda vale, nunca vence sozinho. `hash` é o do documento no instante do traço
 * (`hashDocumento`): se o pedido mudar depois, deixa de bater e pede assinar de novo. `enviada` = já subiu ao orçamento.
 */
export type AssinaturaCampo = {
  imagem: string;
  em: string;
  hash: string;
  lat?: number;
  lng?: number;
  precisao?: number;
  /** LX-11: foto da fachada (JPEG como data URL, já reduzido). Sai do aparelho junto com a assinatura. */
  foto?: string;
  enviada?: boolean;
  /** O `hash_atual` do orçamento no sistema quando ele foi criado a partir do rascunho assinado: é o documento que o cliente viu e vai como `hash_esperado`. */
  hash_servidor?: string;
  /** O sistema recusou a assinatura: o orçamento mudou depois da criação. O cliente precisa assinar de novo o documento de agora. */
  conflito?: boolean;
};

export type RascunhoCampo = {
  /** Chave de idempotência do envio (`Idempotency-Key`, W-04). */
  id: string;
  user_id: string;
  loja_id: string;
  criado_em: string;
  mexido_em: string;
  estado: EstadoRascunho;
  linhas: LinhaCampo[];
  /** Para quem é o pedido (passo 1). Pode existir antes de qualquer linha. */
  cliente?: ClienteCampo;
  /** Como e quando (passo 3); só vale com `confirmado`. */
  pagamento?: PagamentoCampo;
  /** «Mais opções»: desconto geral e observações. */
  desconto?: string;
  desconto_tipo?: "valor" | "percentual";
  observacoes?: string;
  /** CEL-05: «Mais opções» do celular. `frete` em pt-BR; a observação interna é só da equipe. */
  frete?: string;
  observacoes_internas?: string;
  cupom?: string;
  /** O que o sistema calculou para o cupom (`POST /promocoes/simular`); vale enquanto `base` for a do pedido. */
  cupom_calculo?: { base: string; desconto: number; erro?: string };
  /** CEL-05: «venda» quando o pedido começou por «Nova venda» ou a pessoa escolheu na revisão; ausente = orçamento. */
  documento?: "venda";
  /** VU-21: o que mudou ao repetir uma compra; fica até a pessoa dizer «Entendi» e não vai ao sistema. */
  repeticao?: Repeticao;
  /** VC-07: preenchida pelo quadro de assinatura. */
  assinatura?: AssinaturaCampo;
  /** Envio (VC-06): o dia da data do orçamento fica fixo entre tentativas, para a repetição ter o mesmo corpo. */
  data_envio?: string;
  /** VU-30: quando o vendedor confirmou o pedido (enviar ou pôr na fila). Sem sinal ele sobe depois, e é por aqui que conta na visita. */
  confirmado_em?: string;
  enviado_em?: string;
  /** Depois do envio: o orçamento criado. */
  pedido_id?: string;
  numero?: number;
  /** PERM-09: o orçamento entrou no sistema, mas espera a aprovação do escritório. */
  aguarda_aprovacao?: boolean;
  /** O que o sistema (ou a rede) respondeu na última tentativa. */
  erros?: string[];
  /** VC-08: preços que mudaram desde a venda; «Usar os preços novos» os troca nas linhas. */
  mudancas?: MudancaPreco[];
  /** campo-54: o total do sistema que o vendedor já viu, quando difere do mostrado sem preço novo para aplicar: mandar de novo o confirma. */
  total_sistema?: number;
  /** campo-54: o total do orçamento que o sistema gravou, para «No sistema» sem a lista do servidor. */
  total_enviado?: number;
  /** campo-54: o que o vendedor precisa conferir no orçamento que já tinha subido; fica até ele dizer que entendeu. */
  aviso_envio?: string;
  /** VC-08: aviso de uma linha do que a sincronização fez (ex.: «Cliente já existia: pedido ligado ao cadastro existente»). */
  aviso?: string;
};

const EXTRAS = ["frete", "observacoes_internas", "cupom", "cupom_calculo"] as const;
type Extras = Pick<RascunhoCampo, (typeof EXTRAS)[number]>;
type Campos = Pick<RascunhoCampo, "linhas" | "cliente" | "pagamento" | "desconto" | "desconto_tipo" | "observacoes" | "repeticao" | "documento"> & Extras;

type Dono = { user_id: string; loja_id: string };
/** `naoGuardado` (ROB-105): a última gravação do pedido em andamento não ficou no aparelho (sem IndexedDB, cota cheia). Só existe na falha. */
type Estado = { chave: string | null; dono: Dono | null; carregado: boolean; rascunho: RascunhoCampo | null; naoGuardado: boolean };

const chaveDe = (d: Dono) => `${d.user_id}:${d.loja_id}`;

const armazem = criarArmazem<Estado>({ chave: null, dono: null, carregado: false, rascunho: null, naoGuardado: false });
const publicar = armazem.definir;
const gravador = criarGravadorDoRascunho((naoGuardado) => armazem.mesclar({ naoGuardado }));

let geracao = 0;
/** CEL-05: o documento escolhido antes de o pedido existir («Nova venda» com o pedido vazio). Só na memória. */
let proximoDocumento: "venda" | undefined;
/** Lê o pedido da pessoa nesta loja. Trocar de loja ou de pessoa troca o pedido; repetir a mesma chave não faz nada. */
async function carregar(dono: Dono) {
  const chave = chaveDe(dono);
  if (armazem.obter().chave === chave && armazem.obter().carregado) return;
  const minha = ++geracao;
  if (armazem.obter().chave !== null) proximoDocumento = undefined; // outra loja ou pessoa: a escolha era da anterior
  gravador.zerar();
  publicar({ chave, dono, carregado: false, rascunho: null, naoGuardado: false });
  let r = (await lerLocal<RascunhoCampo>(chave)) ?? null;
  if (minha !== geracao) return; // trocou de loja enquanto lia
  if (r && (r.user_id !== dono.user_id || r.loja_id !== dono.loja_id || !Array.isArray(r.linhas) || idadeH(r) > VALIDADE_RASCUNHO_DIAS * 24)) {
    void apagarLocal(chave);
    r = null;
  }
  publicar({ chave, dono, carregado: true, rascunho: r, naoGuardado: false });
}

function salvar(r: RascunhoCampo | null) {
  const { chave, dono } = armazem.obter();
  if (!chave || !dono) return;
  publicar({ ...armazem.obter(), rascunho: r });
  if (r) void gravador.gravar(chave, r);
  else {
    gravador.zerar(); // sem pedido não há o que avisar; apagar e falhar não perde dado (o rascunho já foi descartado)
    void apagarLocal(chave);
  }
}

/**
 * Troca o cliente provisório (cadastrado sem sinal) pelo do sistema no pedido em andamento (VC-08): na memória e no armazém, porque a
 * sincronização roda antes de o pedido ser aberto. `trocar` devolve o rascunho novo, ou `null` se este não é do cliente provisório.
 */
export async function religarNoCarrinho(dono: Dono, trocar: (r: RascunhoCampo) => RascunhoCampo | null) {
  const chave = chaveDe(dono);
  const { chave: aberta, rascunho: aberto } = armazem.obter();
  if (aberta === chave && aberto) {
    const novo = trocar(aberto);
    if (novo) salvar(novo);
    return;
  }
  const r = await lerLocal<RascunhoCampo>(chave);
  const novo = r ? trocar(r) : null;
  // ROB-109: não é a pessoa mexendo (a sincronização roda sozinha, com o pedido fechado), então não há faixa para ligar; se o aparelho não gravar,
  // lança `ArmazemIndisponivel` e o cadastro do cliente fica na fila: a próxima rodada repete a troca (que é idempotente) em vez de deixar o `tmp-…` no disco
  if (novo) exigirGravado(await gravarLocal(chave, novo), "o pedido");
}

/** O pedido como está agora, para quem esperou uma resposta e precisa saber se ele mudou no meio. */
export const rascunhoAgora = () => armazem.obter().rascunho;

/** Traz um rascunho guardado de volta para o pedido em andamento (VC-06). Só da mesma pessoa e loja; o relógio recomeça. */
export function assumirRascunho(r: RascunhoCampo) {
  const { dono } = armazem.obter();
  if (!dono || r.user_id !== dono.user_id || r.loja_id !== dono.loja_id) return;
  salvar({ ...r, estado: "rascunho", mexido_em: new Date().toISOString(), erros: undefined });
}

/** Aplica uma mudança no pedido; sem linha e sem cliente ele deixa de existir (o pedido pode começar pelo cliente). */
function mexer(f: (c: Campos) => Campos) {
  const { dono, rascunho } = armazem.obter();
  if (!dono) return;
  const { linhas, cliente, pagamento, desconto, desconto_tipo, observacoes, repeticao, documento } = rascunho ?? { linhas: [], documento: proximoDocumento };
  const extras = Object.fromEntries(EXTRAS.map((k) => [k, rascunho?.[k]])) as Extras;
  const novo = f({ linhas, cliente, pagamento, desconto, desconto_tipo, observacoes, repeticao, documento, ...extras });
  proximoDocumento = novo.documento;
  if (!novo.linhas.length && !novo.cliente) return salvar(null);
  const agora = new Date().toISOString();
  // a assinatura acompanha o pedido; se o conteúdo mudou, o hash deixa de bater e a tela pede assinar de novo
  // a confirmação (VU-30) vale enquanto o pedido for do mesmo cliente: corrigir o que o sistema recusou não a perde
  const confirmado_em = novo.cliente?.id === cliente?.id ? rascunho?.confirmado_em : undefined;
  novo.linhas = semPrecoVencido(novo.linhas as LinhaCampo[], novo.cliente?.id);
  salvar({ id: rascunho?.id ?? novoId(), user_id: dono.user_id, loja_id: dono.loja_id, criado_em: rascunho?.criado_em ?? agora, mexido_em: agora, estado: "rascunho", assinatura: assinaturaNoCliente(rascunho?.assinatura, cliente?.id, novo.cliente?.id), confirmado_em, ...novo });
}
const mudar = (f: (linhas: Linha[]) => Linha[]) => mexer((c) => ({ ...c, linhas: semLotesDesatualizados(f(c.linhas) as LinhaCampo[]) }));

export function useCarrinho() {
  const { data: me } = useMe();
  const dono = me ? { user_id: me.user_id, loja_id: me.loja_atual.id } : null;
  const chave = dono ? chaveDe(dono) : null;
  const e = useArmazem(armazem);
  useEffect(() => {
    if (dono) void carregar(dono);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- chave resume o dono; o objeto dono muda a cada render
  }, [chave]);

  const meu = !!chave && e.chave === chave;
  const guardado = meu ? e.rascunho : null;
  // campo-54: a promoção de hoje (ou da data do envio já tentado) entra nas linhas aqui; o que fica em memória é o que o vendedor digitou
  const { promos } = useRegrasCampo();
  const dia = guardado?.data_envio ?? hojeISO();
  const rascunho = useMemo(() => (guardado ? { ...guardado, linhas: comPromocoes(guardado.linhas, promos, dia) } : null), [guardado, promos, dia]);
  const linhas = rascunho?.linhas ?? [];
  const qtdDe = (l: Linha) => parseNum(l.quantidade) || 0;
  const subtotal = linhas.reduce((t, l) => t + subCampo(l), 0);

  /** Soma o item (1 un na tabela padrão, ou o que a folha escolheu). Devolve se já estava no pedido e como desfazer. */
  const adicionar = useCallback((item: Item, o: OpcoesAdicionar = {}) => {
    let somou = false;
    const antes = armazem.obter().rascunho?.linhas ?? [];
    mudar((ls) => {
      const r = adicionarLinha(ls, linhaDoItem(item, o));
      somou = r.somou;
      return r.linhas as LinhaCampo[];
    });
    return { somou, desfazer: () => mudar(() => antes) };
  }, []);
  /** Tira uma linha e devolve como desfazer (CEL-05): a linha volta ao mesmo lugar, com quantidade, preço e desconto. */
  const remover = useCallback((item_id: string, variacao: string) => {
    const antes = armazem.obter().rascunho?.linhas ?? [];
    const i = antes.findIndex((l) => l.item_id === item_id && l.variacao === variacao);
    if (i < 0) return () => undefined;
    mudar((ls) => ls.filter((l) => !(l.item_id === item_id && l.variacao === variacao)));
    return () => mudar((ls) => (ls.some((l) => l.item_id === item_id && l.variacao === variacao) ? ls : [...ls.slice(0, i), antes[i], ...ls.slice(i)]));
  }, []);
  const mudarQtd = useCallback((item_id: string, variacao: string, qtd: number) => {
    mudar((ls) => (qtd <= 0 ? ls.filter((l) => !(l.item_id === item_id && l.variacao === variacao)) : ls.map((l) => (l.item_id === item_id && l.variacao === variacao ? { ...l, quantidade: String(arred(qtd, 3)) } : l))));
  }, []);
  /** Muda um campo de uma linha (desconto, quantidade, preço…); o item e a variação identificam a linha. */
  const mudarLinha = useCallback((item_id: string, variacao: string, patch: Partial<Linha>) => {
    mudar((ls) => ls.map((l) => (l.item_id === item_id && l.variacao === variacao ? { ...l, ...patch } : l)));
  }, []);
  // o aviso de uma compra repetida é daquele cliente: trocar de cliente o tira
  const definirCliente = useCallback((cliente: ClienteCampo) => mexer((c) => ({ ...c, cliente, repeticao: c.cliente?.id === cliente.id ? c.repeticao : undefined })), []);
  const definirRepeticao = useCallback((repeticao: Repeticao | undefined) => mexer((c) => ({ ...c, repeticao })), []);
  /** Pagamento escolhido na folha «como e quando»; `confirmado` só vem de «Confirmar». */
  const definirPagamento = useCallback((pagamento: PagamentoCampo) => mexer((c) => ({ ...c, pagamento })), []);
  const definirMais = useCallback((m: { desconto?: string; desconto_tipo?: "valor" | "percentual"; observacoes?: string } & Extras) => mexer((c) => ({ ...c, ...m })), []);
  const definirDocumento = useCallback((documento: "venda" | undefined) => {
    proximoDocumento = documento;
    if (armazem.obter().rascunho) mexer((c) => ({ ...c, documento }));
  }, []);
  const descartar = useCallback(() => {
    proximoDocumento = undefined;
    salvar(null);
  }, []);
  /** O cálculo do cupom é do sistema, não da pessoa: grava sem mudar `mexido_em`, e o pedido parado continua parado. */
  const definirCupomCalculo = useCallback((cupom_calculo: RascunhoCampo["cupom_calculo"]) => {
    const r = rascunhoAgora();
    if (r) salvar({ ...r, cupom_calculo });
  }, []);
  /** REGRAS-78: preço resolvido pelo sistema para a quantidade e o cliente; como o cupom, não mexe em `mexido_em`. */
  const definirPrecoResolvido = useCallback((item_id: string, variacao: string, chave: string, regra: string | undefined) => {
    const r = rascunhoAgora();
    if (!r) return;
    let mudou = false;
    const linhas = r.linhas.map((l) => {
      if (l.item_id !== item_id || l.variacao !== variacao || chaveDoPreco(l, r.cliente?.id) !== chave) return l;
      const nova = comPrecoResolvido(l, regra, r.cliente?.id);
      mudou ||= nova !== l;
      return nova;
    });
    if (mudou) salvar({ ...r, linhas });
  }, []);
  /** Pedido parado: o vendedor decidiu continuar. */
  const retomar = useCallback(() => mudar((ls) => ls), []);

  return {
    carregado: meu && e.carregado,
    rascunho,
    linhas,
    itens: linhas.length,
    unidades: arred(linhas.reduce((t, l) => t + qtdDe(l), 0), 3),
    /** Soma das linhas, já com o desconto e a promoção de cada uma. */
    total: subtotal,
    /** O que o cliente paga: o total das linhas menos o desconto geral (o servidor confere o mesmo cálculo). */
    totalFinal: rascunho ? totalDoPedido(rascunho) : 0,
    frete: rascunho?.frete ?? "",
    freteValor: parseNum(rascunho?.frete) || 0,
    cupom: rascunho?.cupom ?? "",
    cupomCalculo: rascunho?.cupom_calculo,
    cupomDesconto: rascunho ? descontoDoCupom(rascunho) : 0,
    observacoesInternas: rascunho?.observacoes_internas ?? "",
    cliente: rascunho?.cliente,
    pagamento: rascunho?.pagamento,
    desconto: rascunho?.desconto ?? "",
    descontoTipo: rascunho?.desconto_tipo ?? "percentual",
    observacoes: rascunho?.observacoes ?? "",
    parado: parado(rascunho),
    /** campo-54: quanto as promoções tiraram das linhas. */
    economia: linhas.reduce((t, l) => t + (l.promo?.desconto ?? 0), 0),
    /** ROB-105: o aparelho não guardou o pedido em andamento (a tela mostra uma faixa; o envio continua possível com sinal). */
    naoGuardado: meu && e.naoGuardado,
    /** Quantidade do produto no pedido, somando as variações. */
    qtdDe: (item_id: string) => linhas.filter((l) => (l.pai_id ?? l.item_id) === item_id).reduce((t, l) => t + qtdDe(l), 0),
    /** Unidades de um grupo no pedido (selo «N no pedido»). */
    qtdNoGrupo: (grupo_id: string | null) => linhas.filter((l) => (l.grupo_id ?? null) === grupo_id).reduce((t, l) => t + qtdDe(l), 0),
    adicionar,
    mudarQtd,
    remover,
    mudarLinha,
    definirCliente,
    definirRepeticao,
    definirPagamento,
    definirMais,
    definirCupomCalculo,
    definirPrecoResolvido,
    documento: rascunho ? rascunho.documento : proximoDocumento,
    definirDocumento,
    descartar,
    retomar,
  };
}
