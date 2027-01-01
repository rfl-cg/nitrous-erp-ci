// Regras de apresentação do pedido por passos do Modo vendedor (VC-04): o próximo passo que falta, o pagamento em duas
// perguntas, a frase-resumo e os «pontos para conferir». Funções puras, sem React e sem rede. O que é regra de negócio
// (teto de desconto, código de gerente, preço, estoque do servidor) mora no servidor: aqui só se monta o pedido e se
// mostra o que ele responde (`POST /campo/conferir`).
import type { Schemas } from "@nitrous/api-client";
import { brl, plural } from "../../lib/format";
import { hojeISO, NOMES_MES, somaDias } from "../../lib/datas.ts";
import { saldoVendavel } from "./alternativas-regras.ts";
import { bruto as brutoDe, cronograma, lotesDoEnvio, sub, type Linha } from "../vendas/blocos-calculo";
import type { RascunhoCampo } from "./carrinho";
import { subCampo } from "./carrinho-calculo.ts";
import { formaAceitaPrazo, parcelasDoPlano, prazoDoPlano, type PlanoPagamento } from "./pagamento-regras.ts";
import { apiNum, arred, n2, parseNum, virgula } from "../../lib/numeros";
import { gravarJson, lerJson } from "../../lib/armazenamento";

type Forma = Schemas["FormaPagamento"];

// ---------- Total ----------

/** Total depois do desconto geral (o mesmo arredondamento do servidor: desconto em centavos, total em centavos). */
export function totalComDesconto(subtotal: number, desconto?: string, tipo: "valor" | "percentual" = "percentual"): number {
  const d = parseNum(desconto ?? "") || 0;
  const valor = tipo === "percentual" ? arred((subtotal * d) / 100) : d;
  return Math.max(0, arred(subtotal - valor));
}


type TotaisDoPedido = Pick<RascunhoCampo, "linhas" | "desconto" | "desconto_tipo" | "frete" | "cupom" | "cupom_calculo" | "cliente">;

/** O que o cálculo do cupom leu: mudou cupom, cliente, item, quantidade, preço ou desconto, o valor guardado deixa de valer. */
export const baseDoCupom = (r: Pick<TotaisDoPedido, "linhas" | "cupom" | "cliente">) =>
  JSON.stringify([r.cupom, r.cliente?.id ?? "", r.linhas.map((l) => [l.item_id, l.variacao, parseNum(l.quantidade), parseNum(l.valor_unit), l.desconto, l.desconto_tipo, l.tabela_id])]);

/** O desconto do cupom que o sistema calculou para o pedido como está agora; sem cálculo em dia, zero. */
export const descontoDoCupom = (r: Pick<TotaisDoPedido, "linhas" | "cupom" | "cupom_calculo" | "cliente">) => (r.cupom && r.cupom_calculo?.base === baseDoCupom(r) ? r.cupom_calculo.desconto : 0);

/** O que o cliente paga, na ordem do servidor: linhas menos o cupom, menos o desconto geral, mais o frete. */
export function totalDoPedido(r: TotaisDoPedido): number {
  const subtotal = r.linhas.reduce((t, l) => t + subCampo(l), 0);
  const semCupom = Math.max(0, arred(subtotal - descontoDoCupom(r)));
  return arred(totalComDesconto(semCupom, r.desconto, r.desconto_tipo) + (parseNum(r.frete) || 0));
}

/** Desconto total (linhas e geral) sobre o bruto, em %: o que o teto do perfil compara. */
export function descontoTotalPct(linhas: Linha[], desconto?: string, tipo: "valor" | "percentual" = "percentual"): number {
  const bruto = linhas.reduce((t, l) => t + brutoDe(l), 0);
  if (bruto <= 0) return 0;
  const subtotal = linhas.reduce((t, l) => t + sub(l), 0);
  return arred(((bruto - totalComDesconto(subtotal, desconto, tipo)) / bruto) * 100);
}

// ---------- Pagamento: «como» e «quando» ----------

/** Quando paga: presets que viram uma parcela (com a data pronta), o parcelado e o plano de parcelas do celular (CEL-05). */
export type Quando = "avista" | "dias15" | "dias30" | "outra" | "parcelado" | "plano";

export type PagamentoCampo = {
  /** Só «Confirmar» marca como confirmado: a forma herdada do pedido anterior não vale (L7). */
  confirmado: boolean;
  forma_id: string;
  forma_nome: string;
  quando: Quando;
  /** Dia (AAAA-MM-DD) em que o pagamento foi confirmado: os presets contam a partir dele. */
  base: string;
  /** «Outra data». */
  data?: string;
  /** Parcelado: número de parcelas e dias entre elas. */
  n: number;
  intervalo: number;
  /** Parcelado: a 1ª parcela vence hoje (entrada) em vez de daqui a um intervalo. */
  entrada: boolean;
  /** Plano: parcelas com prazo e valor próprios, com ou sem entrada (boleto e cartão de crédito). */
  plano?: PlanoPagamento;
  /** A modalidade da forma escolhida (o rascunho antigo não tem). */
  forma_tipo?: Forma["tipo"];
};

export const DIAS_QUANDO: Partial<Record<Quando, number>> = { avista: 0, dias15: 15, dias30: 30 };

export const novoPagamento = (hoje: string): PagamentoCampo => ({ confirmado: false, forma_id: "", forma_nome: "", quando: "avista", base: hoje, n: 2, intervalo: 30, entrada: false });

/** Maior número de parcelas da forma. A lista de formas do vendedor não traz o limite por forma (só o Financeiro enxerga); aqui vale a modalidade: parcelamento só no boleto e no cartão de crédito (CEL-05), até 12. O servidor continua conferindo. */
export const maxParcelas = (f?: Pick<Forma, "tipo">) => (f && !formaAceitaPrazo(f.tipo) ? 1 : 12);

export type ParcelaCampo = { vencimento: string; valor: string; forma_id: string };

/** Data nunca no passado: vencimento anterior a hoje vai para hoje (L11). */
const noMinimoHoje = (iso: string, hoje: string) => (iso < hoje ? hoje : iso);

/**
 * Parcelas do pagamento para um total. O prazo é sempre recalculado do total atual (prazo automático, L12) e usa o mesmo
 * gerador do formulário de Vendas (`cronograma`). Valores em pt-BR, como o resto do estado das linhas.
 */
export function parcelasDe(p: PagamentoCampo, total: number, hoje: string): ParcelaCampo[] {
  if (p.quando === "plano" && p.plano) return parcelasDoPlano(p.plano, total, p.base, hoje, p.forma_id).map((x) => ({ vencimento: x.vencimento, valor: n2(x.valor), forma_id: x.forma_id }));
  if (p.quando === "parcelado") {
    const primeiro = p.entrada ? p.base : somaDias(p.base, p.intervalo || 30);
    return cronograma(total, p.n, p.intervalo, primeiro, p.forma_id).map((x) => ({ vencimento: noMinimoHoje(x.vencimento, hoje), valor: x.valor, forma_id: p.forma_id }));
  }
  const venc = p.quando === "outra" ? p.data || p.base : somaDias(p.base, DIAS_QUANDO[p.quando] ?? 0);
  return [{ vencimento: noMinimoHoje(venc, hoje), valor: n2(total), forma_id: p.forma_id }];
}

/** A condição do `PedidoInput`: mais de uma parcela é parcelado. */
export const condicaoDe = (p: PagamentoCampo): "avista" | "parcelado" =>
  p.quando === "parcelado" || (p.quando === "plano" && !!p.plano && p.plano.parcelas.length + (p.plano.entrada ? 1 : 0) > 1) ? "parcelado" : "avista";

/** «18 de novembro» a partir de AAAA-MM-DD. */
export function dataExtenso(iso: string, curta = false): string {
  const [, m, d] = iso.split("-").map(Number);
  if (!m || !d) return "";
  return curta ? `${d} ${NOMES_MES[m - 1].slice(0, 3)}` : `${d} de ${NOMES_MES[m - 1]}`;
}

/** Texto do prazo: «à vista (hoje)», «em 15 dias», «3x de 30 em 30 dias»… */
export function prazoTexto(p: PagamentoCampo): string {
  switch (p.quando) {
    case "avista":
      return "à vista (hoje)";
    case "dias15":
      return "em 15 dias";
    case "dias30":
      return "em 30 dias";
    case "outra":
      return p.data ? `em ${dataExtenso(p.data)}` : "em outra data";
    case "plano":
      return p.plano ? prazoDoPlano(p.plano, p.forma_tipo) : "a prazo";
    case "parcelado":
      return `${p.n}x de ${p.intervalo} em ${p.intervalo} ${plural(p.intervalo, "dia", "dias")}`;
  }
}

/** «PIX · à vista (hoje)» para o cartão de pagamento e o botão «Confirmar». */
export const pagamentoResumo = (p: PagamentoCampo) => `${p.forma_nome || "Forma de pagamento"} · ${prazoTexto(p)}`;

/** A condição em poucas letras para o cartão da lista: «PIX à vista», «Boleto 3x/30d»; sem confirmar, «sem pagamento». */
export function pagamentoCurto(p: PagamentoCampo | undefined) {
  if (!p?.confirmado) return "sem pagamento";
  const quando = p.quando === "avista" ? "à vista" : p.quando === "parcelado" ? `${p.n}x/${p.intervalo}d` : prazoTexto(p);
  return `${p.forma_nome || "Forma de pagamento"} ${quando}`;
}

/** Formas que o vendedor escolhe no campo: ativas e sem vale-compra (o vale pede um código que só o formulário completo digita). */
export const formasDoCampo = (formas: Forma[] | undefined) => (formas ?? []).filter((f) => f.ativo && f.tipo !== "vale");

const PREFERIDAS: Forma["tipo"][] = ["pix", "boleto", "dinheiro"];

/** As 3 favoritas: mais usadas pela pessoa nesta loja; no empate, PIX, boleto, dinheiro e depois pelo nome (L13). */
export function favoritas(formas: Forma[], usos: Record<string, number>, max = 3): Forma[] {
  const pref = (f: Forma) => (PREFERIDAS.includes(f.tipo) ? PREFERIDAS.indexOf(f.tipo) : PREFERIDAS.length);
  return [...formas].sort((a, b) => (usos[b.id] ?? 0) - (usos[a.id] ?? 0) || pref(a) - pref(b) || a.nome.localeCompare(b.nome, "pt-BR")).slice(0, max);
}

const CHAVE_USOS = (dono: string) => `nitrous:campo:formas-usadas:${dono}`;

export function lerUsoFormas(dono: string): Record<string, number> {
  return lerJson("local", CHAVE_USOS(dono), {}, (v): v is Record<string, number> => typeof v === "object");
}

export function registrarUsoForma(dono: string, formaId: string) {
  const usos = lerUsoFormas(dono);
  usos[formaId] = (usos[formaId] ?? 0) + 1;
  gravarJson("local", CHAVE_USOS(dono), usos); // sem armazenamento: as favoritas ficam na ordem padrão
}

// ---------- Próximo passo ----------

export type ChavePasso = "cliente" | "produtos" | "pagamento" | "revisar";
export const PASSOS: { chave: ChavePasso; nome: string; acao: string }[] = [
  { chave: "cliente", nome: "Cliente", acao: "selecionar o cliente" },
  { chave: "produtos", nome: "Produtos", acao: "selecionar os produtos" },
  { chave: "pagamento", nome: "Pagamento", acao: "selecionar o pagamento" },
  { chave: "revisar", nome: "Revisar", acao: "revisar o pedido" },
];

export type Pendencia = { passo: 1 | 2 | 3 | 4; chave: ChavePasso; texto: string };

/** Cada passo já está pronto? (revisar nunca: é o fim do caminho). */
export function feitos(r: Pick<RascunhoCampo, "cliente" | "linhas" | "pagamento"> | null): boolean[] {
  return [!!r?.cliente, !!r?.linhas.length, !!r?.pagamento?.confirmado, false];
}

/**
 * O passo que falta, na ordem cliente → produtos → pagamento confirmado → revisar. O botão do pé («Passo N de 4: …») e a
 * trilha leem o mesmo resultado, então o botão trava no primeiro passo incompleto. Pedido mínimo e crédito não são passos:
 * aparecem como pontos para conferir.
 */
export function pendencia(r: Pick<RascunhoCampo, "cliente" | "linhas" | "pagamento"> | null): Pendencia {
  const f = feitos(r);
  const i = f.findIndex((x) => !x);
  const p = PASSOS[i < 0 ? 3 : i];
  return { passo: (p ? PASSOS.indexOf(p) + 1 : 4) as Pendencia["passo"], chave: p.chave, texto: `Passo ${PASSOS.indexOf(p) + 1} de 4: ${p.acao}` };
}

// ---------- Frase-resumo e pontos para conferir ----------

export type Trecho = { t: string; forte?: boolean; destaque?: boolean };

/** «Mercadinho vai pagar R$ 1.008,40 à vista, no PIX.» em trechos, para o destaque. */
export function fraseResumo(r: Pick<RascunhoCampo, "cliente" | "pagamento">, total: number): Trecho[] {
  const p = r.pagamento;
  const quando = p ? (p.quando === "parcelado" ? `em ${p.n}x` : p.quando === "avista" ? "à vista" : prazoTexto(p)) : "";
  const cabeca: Trecho[] = [{ t: r.cliente?.nome ?? "O cliente", forte: true }, { t: " vai pagar " }, { t: brl(total), forte: true, destaque: true }];
  if (!p) return [...cabeca, { t: "." }];
  return [...cabeca, { t: " " }, { t: quando, destaque: true }, { t: ", " }, { t: p.forma_nome ? `no ${p.forma_nome}` : "", forte: true }, { t: "." }];
}

export type Ponto = { chave: string; texto: string; forte?: string };

export type ContextoPontos = {
  descontoMaxPct: number | null;
  /** CRM-G11: saldo flex do mês guardado no aparelho (null = flex desligado). Acima do teto, o desconto sai dele; o servidor confere no envio. */
  saldoFlex?: number | null;
  /** Pedidos do cliente hoje (orçamentos e vendas). */
  pedidosHoje?: { n: number; total: number };
  /** Crédito do cliente: só quando o perfil enxerga a ficha. */
  credito?: { limite?: string; emUso?: string; situacao?: string } | null;
  total: number;
};

/** Pontos que o campo sabe sozinho (estoque do catálogo, preço abaixo da tabela, desconto, crédito, pedido hoje). O servidor acrescenta os dele. */
export function pontosParaConferir(r: Pick<RascunhoCampo, "linhas" | "desconto" | "desconto_tipo">, c: ContextoPontos): Ponto[] {
  const out: Ponto[] = [];
  for (const l of r.linhas) {
    const q = parseNum(l.quantidade) || 0;
    const nome = l.variacao ? `${l.nome} ${l.variacao}` : l.nome;
    const saldo = saldoVendavel(l, hojeISO()); // ALT-01b
    if (l.tipo === "produto" && q > saldo) {
      out.push({ chave: `estoque:${l.item_id}`, forte: `${nome}:`, texto: `${virgula(String(q))} ${l.unidade || "un"} pedida${q === 1 ? "" : "s"}, ${virgula(String(saldo))} em estoque.` });
    }
    const tabela = l.precos.find((p) => p.tabela_id === l.tabela_id)?.valor;
    if (tabela && (parseNum(l.valor_unit) || 0) < Number(tabela) - 0.004) {
      out.push({ chave: `preco:${l.item_id}`, forte: `${nome}:`, texto: `preço ${brl(apiNum(l.valor_unit))} abaixo da tabela (${brl(tabela)}).` });
    }
  }
  const pct = descontoTotalPct(r.linhas, r.desconto, r.desconto_tipo);
  if (c.descontoMaxPct !== null && pct > c.descontoMaxPct + 0.001) {
    out.push({
      chave: "desconto",
      forte: `Desconto de ${n2(pct)}%`,
      texto: c.saldoFlex != null
        ? `excede o teto do seu perfil (${n2(c.descontoMaxPct)}%). O excedente é debitado do seu saldo flex (${brl(c.saldoFlex)} na última sincronização); o sistema confere o saldo no envio. Se o saldo for insuficiente, o pedido volta para revisão: corrija o desconto ou solicite o código do gerente e envie novamente (o reenvio não duplica o pedido).`
        : `excede o teto do seu perfil (${n2(c.descontoMaxPct)}%). Solicite o código do gerente.`,
    });
  }
  const cr = c.credito;
  if (cr?.situacao === "atrasado") out.push({ chave: "credito:atraso", forte: "O cliente tem contas em atraso.", texto: "" });
  const limite = Number(cr?.limite);
  if (cr && Number.isFinite(limite) && limite > 0 && limite - (Number(cr.emUso) || 0) < c.total) {
    out.push({ chave: "credito", forte: "Limite de crédito:", texto: `disponível ${brl(limite - (Number(cr.emUso) || 0))} para um pedido de ${brl(c.total)}.` });
  }
  if (c.pedidosHoje && c.pedidosHoje.n > 0) {
    out.push({ chave: "hoje", texto: `já tem ${c.pedidosHoje.n === 1 ? "1 pedido" : `${c.pedidosHoje.n} pedidos`} hoje (${brl(c.pedidosHoje.total)}).`, forte: "O cliente" });
  }
  return out;
}

// ---------- Envio ----------

/**
 * campo-54: o que o vendedor pode mudar no rascunho, para o sistema dizer se um novo envio é o mesmo (`offline_conteudo`): o corpo do
 * envio com o dia fixo, sem o código do gerente. O dia do envio e o total confirmado não contam.
 */
export const conteudoDoRascunho = (r: RascunhoCampo, vendedorId?: string) => JSON.stringify({ ...montarPedidoInput(r, "2000-01-01"), vendedor_id: vendedorId, documento: r.documento });

/**
 * O pedido como o servidor o recebe (`PedidoInput`). Serve à conferência de hoje e é a entrada do envio do VC-06: lá o
 * `Idempotency-Key` é `rascunho.id` e o 422 volta para os «pontos para conferir». O pedido nasce como orçamento (§17.2).
 */
export function montarPedidoInput(r: RascunhoCampo, hoje: string, codigoGerente?: string, totalConfirmado?: number): Schemas["PedidoInput"] {
  // as parcelas somam o que o cliente paga, já com a promoção; o servidor calcula a promoção de novo ao gravar
  // campo-54: o total do sistema que o vendedor confirmou vale para as parcelas: sem isso o envio seria recusado pela soma
  const final = totalConfirmado ?? totalDoPedido(r);
  const pag = r.pagamento;
  return {
    cliente_id: r.cliente?.id,
    data: hoje,
    itens: r.linhas.map((l) => ({ item_id: l.item_id, quantidade: apiNum(l.quantidade), tabela_id: l.tabela_id || undefined, valor_unit: apiNum(l.valor_unit), desconto: apiNum(l.desconto), desconto_tipo: l.desconto_tipo, ...(l.manual ? { preco_origem: "manual" } : {}), ...lotesDoEnvio(l) })),
    desconto: apiNum(r.desconto ?? ""),
    desconto_tipo: r.desconto_tipo ?? "percentual",
    condicao: pag ? condicaoDe(pag) : "sem",
    parcelas: pag ? parcelasDe(pag, final, hoje).map((p) => ({ vencimento: p.vencimento, valor: apiNum(p.valor), forma_id: p.forma_id || undefined, observacao: "" })) : [],
    observacoes: r.observacoes ?? "",
    // CEL-05: só quando preenchidos, para o rascunho guardado antes continuar sendo o mesmo envio
    ...((parseNum(r.frete) || 0) > 0 ? { frete: apiNum(r.frete!) } : {}),
    ...(r.cupom ? { cupom_codigo: r.cupom } : {}),
    ...(r.observacoes_internas?.trim() ? { observacoes_internas: r.observacoes_internas } : {}),
    codigo_gerente: codigoGerente || undefined,
  };
}
