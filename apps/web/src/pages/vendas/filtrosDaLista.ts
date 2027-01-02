// Os filtros das listas de vendas e de orçamentos, o que eles pedem à API e o que uma visão salva guarda deles. A tela do
// computador e a do celular usam as mesmas regras (CEL-06); só o lugar onde o estado fica é de cada uma.
import { periodoDoMes, type Periodo } from "../../lib/datas";
import { api } from "../../lib/session";

export const FILTROS_VAZIOS = { numero: "", entrega_de: "", entrega_ate: "", centro_custo_id: "", canal_id: "", tipo: "", campo_extra: "", valor_extra: "", vencidos: "", motivo_perda_id: "", aguardando: "", loja_id: "", vendedor_id: "", valor_de: "", valor_ate: "" };
export type Filtros = typeof FILTROS_VAZIOS;
/** Com uma loja só, «todas» (de um endereço ou de uma visão salva) é o padrão: sem rótulo, coluna forçada nem filtro contado. */
export const lojaDoFiltro = (f: Filtros, lojas: number): Filtros => (lojas <= 1 && f.loja_id === "todas" ? { ...f, loja_id: "" } : f);
/** As informações da lista antes de a pessoa escolher as dela (guardadas em `colunas-venda` e `colunas-orcamento`). */
export const COLUNAS_PADRAO: string[] = ["numero", "nfe", "cliente", "data", "situacao", "valor"];
export type Escolhido = { id: string; nome: string } | null;
export type EstadoDaLista = { periodo: Periodo; q: string; sit: string; f: Filtros; cliente: Escolhido; item: Escolhido };

export const estadoInicial = (): EstadoDaLista => ({ periodo: periodoDoMes(), q: "", sit: "", f: FILTROS_VAZIOS, cliente: null, item: null });

/** Os parâmetros da lista na API. `busca` é o texto já atrasado (quem digita não dispara uma consulta por letra). */
export function consultaDaLista({ periodo, sit, f, cliente, item }: EstadoDaLista, busca: string) {
  return {
    q: busca || undefined,
    situacao_id: sit || undefined,
    de: periodo.de || undefined,
    ate: periodo.ate || undefined,
    numero: Number(f.numero) || undefined,
    entrega_de: f.entrega_de || undefined,
    entrega_ate: f.entrega_ate || undefined,
    centro_custo_id: f.centro_custo_id || undefined,
    canal_id: f.canal_id || undefined,
    tipo: (f.tipo || undefined) as "produto" | undefined,
    campo_extra: f.campo_extra || undefined,
    valor_extra: f.valor_extra || undefined,
    vencidos: f.vencidos === "sim" ? true : undefined,
    aguardando_assinatura: f.aguardando === "sim" ? true : undefined,
    loja_id: f.loja_id || undefined,
    vendedor_id: f.vendedor_id || undefined,
    valor_de: f.valor_de || undefined,
    valor_ate: f.valor_ate || undefined,
    motivo_perda_id: f.motivo_perda_id || undefined,
    cliente_id: cliente?.id,
    item_id: item?.id,
  };
}

/** Quantos filtros da busca avançada estão valendo (período, busca e situação não contam). */
export const filtrosAtivos = ({ f, cliente, item }: EstadoDaLista) => Object.values(f).filter(Boolean).length + (cliente ? 1 : 0) + (item ? 1 : 0);

/** O que uma visão salva guarda: os filtros (todos em texto) e as colunas. */
export const visaoDaLista = ({ periodo, q, sit, f, cliente, item }: EstadoDaLista, colunas: string[]) => ({
  filtros: Object.fromEntries(
    Object.entries({
      ...f, q, situacao_id: sit, de: periodo.de, ate: periodo.ate, periodo_rotulo: periodo.rotulo,
      cliente_id: cliente?.id ?? "", item_id: item?.id ?? "",
    }).filter(([, v]) => v),
  ) as Record<string, string>,
  colunas,
});

/** O estado que a visão pede. Ela guarda só os ids: o nome do cliente e do item vem depois (`nomearEscolhidos`). */
export function estadoDaVisao(filtros: Record<string, string>): EstadoDaLista {
  const g = filtros;
  return {
    q: g.q ?? "",
    sit: g.situacao_id ?? "",
    periodo: g.de || g.ate ? { de: g.de ?? "", ate: g.ate ?? "", rotulo: g.periodo_rotulo ?? "" } : periodoDoMes(),
    f: { ...FILTROS_VAZIOS, ...Object.fromEntries(Object.keys(FILTROS_VAZIOS).map((k) => [k, g[k] ?? ""])) },
    cliente: g.cliente_id ? { id: g.cliente_id, nome: "Cliente indisponível" } : null,
    item: g.item_id ? { id: g.item_id, nome: "Item indisponível" } : null,
  };
}

/** O nome vem da consulta de quem abre (com a permissão dela) e, sem acesso, fica o aviso. */
export function nomearEscolhidos({ cliente, item }: EstadoDaLista, aoNomear: (campo: "cliente" | "item", id: string, nome: string) => void) {
  if (cliente) api.call(api.client.GET("/clientes/{id}", { params: { path: { id: cliente.id } } })).then((c) => aoNomear("cliente", cliente.id, c.nome), () => {});
  // a consulta da linha de venda responde produto, variação e serviço (a ficha do produto não abre variação)
  if (item) api.call(api.client.GET("/vendas/item/{id}", { params: { path: { id: item.id } } })).then((i) => aoNomear("item", item.id, i.nome), () => {});
}
