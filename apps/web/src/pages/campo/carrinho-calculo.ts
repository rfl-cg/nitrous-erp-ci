// Contas puras do pedido em andamento do Modo vendedor (TEST-91): quando o pedido «parou» (8 h) e a linha de um item do catálogo, com preço da tabela
// padrão. Sem React, sem IndexedDB e sem `session`, para carregar no Node (teste de unidade). Saíram de `carrinho.ts` sem mudar nada;
// `carrinho.ts` as reexporta, então nenhum import de fora mudou.
import type { Schemas } from "@nitrous/api-client";
import { arred, n2, numeroEntre, parseNum } from "../../lib/numeros.ts";
import { sub, type Linha } from "../vendas/blocos-calculo.ts";
import { calcularPromocoes, type PromocaoAparelho } from "./promocoes-calculo.ts";
import type { RascunhoCampo } from "./carrinho";

export type Item = Schemas["CampoItem"];
type Variacao = Schemas["CampoVariacao"];

/** Linha do pedido de campo: a do formulário completo mais o que o catálogo precisa saber dela (pai e grupo da variação). */
export type LinhaCampo = Linha & { pai_id?: string; grupo_id?: string | null; validades?: Item["validades"]; promo?: PromoDaLinha };

/**
 * campo-54: a promoção da linha, em R$, e de onde veio. É calculada no aparelho (`comPromocoes`) a partir das promoções que o
 * servidor manda e vai junto quando o rascunho é guardado: é o total que o vendedor mostrou ao cliente.
 */
export type PromoDaLinha = { desconto: number; origem: string };

/** O que o servidor manda (`GET /campo/regras`) para o preço «de/por». */
export type RegrasPromo = { promocoes?: PromocaoAparelho[] | null; regras_de_preco?: boolean };

/** Total da linha com o desconto manual e o da promoção. */
export const subCampo = (l: LinhaCampo) => Math.max(0, arred(sub(l) - (l.promo?.desconto ?? 0)));

/** O preço digitado à mão não recebe promoção: o marcado, ou (empresa com regra de preço) o diferente do da tabela, como no servidor. */
function travada(l: LinhaCampo, regrasDePreco: boolean) {
  if (l.manual) return true;
  const base = l.precos?.find((p) => p.tabela_id === l.tabela_id)?.valor;
  return regrasDePreco && base !== undefined && Math.abs((parseNum(l.valor_unit) || 0) - Number(base)) > 0.00005;
}

/**
 * As linhas com a promoção vigente em `data` (AAAA-MM-DD, a do documento). Sem `regras` (ainda não lidas, sem permissão) as
 * linhas voltam como estão, para não apagar o que o rascunho guardou.
 */
export function comPromocoes(linhas: LinhaCampo[], regras: RegrasPromo | undefined, data: string): LinhaCampo[] {
  if (!regras?.promocoes || (!regras.promocoes.length && !linhas.some((l) => l.promo))) return linhas;
  const descontos = calcularPromocoes(
    linhas.map((l) => ({
      item_id: l.item_id,
      pai_id: l.pai_id,
      grupo_id: l.grupo_id,
      qtd: parseNum(l.quantidade) || 0,
      valor: parseNum(l.valor_unit) || 0,
      desconto: parseNum(l.desconto) || 0,
      percentual: l.desconto_tipo === "percentual",
      travada: travada(l, !!regras.regras_de_preco),
    })),
    regras.promocoes,
    data,
  );
  return linhas.map((l, i) => {
    const d = descontos[i];
    if (!d && !l.promo) return l;
    const { promo: _antes, ...resto } = l;
    return d ? { ...resto, promo: { desconto: d.desconto, origem: d.origem } } : resto;
  });
}

/** Escolhas da folha do produto; sem elas, soma 1 na tabela padrão (o «+» rápido do catálogo). */
export type OpcoesAdicionar = { lotes?: Linha["lotes"]; variacao?: Variacao; tabela_id?: string; valor_unit?: string; quantidade?: number; negociado?: boolean };

/** Até aqui o pedido volta como estava (L25 do LUXUS). Depois fica «parado»: continua guardado, mas pede uma escolha. */
export const VALIDADE_CARRINHO_H = 8;

/** Sem assinatura, o rascunho some depois disto (§17.8), e só então. */
export const VALIDADE_RASCUNHO_DIAS = 30;

const HORA = 3_600_000;

/** Idade do último toque no pedido, em horas (relógio do aparelho; a hora do servidor chega com o envio, VC-05). */
export const idadeH = (r: RascunhoCampo, agora = Date.now()) => (agora - new Date(r.mexido_em).getTime()) / HORA;
export const parado = (r: RascunhoCampo | null) => !!r && idadeH(r) > VALIDADE_CARRINHO_H;

/** Preço da tabela padrão da loja (a primeira, se nenhuma for). */
export const precoPadrao = (i: Item) => (i.precos.find((p) => p.padrao) ?? i.precos[0])?.valor;

/**
 * Preço unitário de quem entra por uma embalagem com preço próprio: o preço dela ÷ fator, em 4 casas, a precisão do pedido. Sem preço
 * próprio vale o da tabela (indefinido aqui). É a mesma conta do leitor de código e de «Repetir».
 */
export function valorDaEmbalagem(e: { fator: string; preco?: string } | undefined): string | undefined {
  const fator = Number(e?.fator) || 1;
  const preco = Number(e?.preco) || 0;
  return preco > 0 ? numeroEntre(arred(preco / fator, 4), 2, 4) : undefined;
}

/** Linha do pedido a partir de um item do catálogo de campo, na tabela padrão da loja (a primeira, se nenhuma for). */
export function linhaDoItem(item: Item, o: OpcoesAdicionar = {}): LinhaCampo {
  // variação: o preço, o saldo e o item gravado no pedido são os dela (como em `linhaDe`, do formulário completo)
  const precos = o.variacao ? o.variacao.precos : item.precos;
  const tabela = precos.find((p) => p.tabela_id === o.tabela_id) ?? precos.find((p) => p.padrao) ?? precos[0];
  return {
    item_id: o.variacao?.item_id ?? item.id,
    pai_id: item.id,
    grupo_id: item.grupo_id,
    tipo: item.tipo as Linha["tipo"],
    nome: item.nome,
    codigo: o.variacao?.codigo ?? item.codigo,
    ...(item.foto_id ? { foto_id: item.foto_id } : {}), // a linha mostra a foto; o pedido enviado não a leva
    unidade: item.unidade,
    variacao: o.variacao?.variacao ?? "",
    variacoes: item.variacoes.map((v) => ({ codigo: v.codigo, estoque: v.estoque, item_id: v.item_id, variacao: v.variacao })),
    precos,
    estoque: o.variacao?.estoque ?? item.estoque,
    ...((o.variacao ?? item).validades ? { validades: (o.variacao ?? item).validades } : {}), // ALT-01b: para mostrar o saldo vendável
    detalhes: "",
    quantidade: String(o.quantidade ?? 1),
    tabela_id: tabela?.tabela_id ?? "",
    valor_unit: o.valor_unit ?? n2(tabela?.valor ?? "0"),
    desconto: "",
    desconto_tipo: "valor",
    ...(o.negociado ? { manual: true } : {}), // preço combinado na Conta da venda: não recebe promoção
    ...(o.lotes?.length ? { lotes: o.lotes } : {}),
  };
}

/** Como no formulário completo, mudar a quantidade devolve o lote à escolha do sistema: a escolha precisa somar a quantidade. */
export function semLotesDesatualizados<T extends Pick<Linha, "lotes" | "quantidade">>(linhas: T[]): T[] {
  const vale = (l: T) => !l.lotes?.length || Math.abs(l.lotes.reduce((t, x) => t + (parseNum(x.quantidade) || 0), 0) - (parseNum(l.quantidade) || 0)) < 0.0005;
  return linhas.map((l) => (vale(l) ? l : { ...l, lotes: undefined }));
}
