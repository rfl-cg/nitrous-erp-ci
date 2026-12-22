// Contas puras do pedido em andamento do Modo vendedor (TEST-91): quando o pedido «parou» (8 h) e a linha de um item do catálogo, com preço da tabela
// padrão. Sem React, sem IndexedDB e sem `session`, para carregar no Node (teste de unidade). Saíram de `carrinho.ts` sem mudar nada;
// `carrinho.ts` as reexporta, então nenhum import de fora mudou.
import type { Schemas } from "@nitrous/api-client";
import { n2 } from "../../lib/numeros";
import type { Linha } from "../vendas/blocos";
import type { RascunhoCampo } from "./carrinho";

export type Item = Schemas["CampoItem"];
type Variacao = Schemas["CampoVariacao"];

/** Linha do pedido de campo: a do formulário completo mais o que o catálogo precisa saber dela (pai e grupo da variação). */
export type LinhaCampo = Linha & { pai_id?: string; grupo_id?: string | null; validades?: Item["validades"] };

/** Escolhas da folha do produto; sem elas, soma 1 na tabela padrão (o «+» rápido do catálogo). */
export type OpcoesAdicionar = { variacao?: Variacao; tabela_id?: string; valor_unit?: string; quantidade?: number };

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
  };
}
