import type { Schemas } from "@nitrous/api-client";
import { useQuery } from "@tanstack/react-query";
import { useNavigate, useRouterState } from "@tanstack/react-router";
import { api, useCan } from "../../lib/session";
import { Tabs } from "../../ui/ui";
import type { OpcoesAviso } from "../../lib/query-client";
import "./vendas.css";

export { dataBRd, hoje, periodoDoMes, PeriodoPicker, SituacaoSelo, VazioPeriodo, type Periodo } from "../estoque/comum";

export type Etapa = "orcamento" | "venda";
export type Pedido = Schemas["Pedido"];

/** O que muda entre orçamento e venda (o documento é o mesmo). */
export const ETAPA = {
  orcamento: { rota: "/orcamentos", nome: "orçamento", Nome: "Orçamento", plural: "Orçamentos", artigo: "o", perm: "vendas.orcamentos", api: "/orcamentos" },
  venda: { rota: "/vendas", nome: "venda", Nome: "Venda", plural: "Vendas", artigo: "a", perm: "vendas.vendas", api: "/vendas" },
} as const;

export function VendasTabs() {
  const path = useRouterState({ select: (s) => s.location.pathname });
  const nav = useNavigate();
  const can = useCan();
  const items = [
    { value: "/orcamentos", label: "Orçamentos", perm: "vendas.orcamentos.ver" },
    { value: "/vendas", label: "Vendas", perm: "vendas.vendas.ver" },
    { value: "/vendas/devolucoes", label: "Trocas e devoluções", perm: "vendas.devolucoes.ver" },
    { value: "/vendas/garantia", label: "Garantia", perm: "vendas.vendas.ver|vendas.devolucoes.ver" },
    { value: "/vendas/vale-compras", label: "Vale-compras", perm: "vendas.vales.ver" },
    { value: "/vendas/comissoes", label: "Comissões", perm: "vendas.comissoes.ver" },
    { value: "/vendas/rotas-visita", label: "Rotas de visita", perm: "rotas.ver|rotas.editar" },
    { value: "/vendas/crm-campo", label: "CRM de campo", perm: "rotas.ver|rotas.editar" },
    { value: "/vendas/auxiliares", label: "Opções auxiliares", perm: "vendas.auxiliares.ver|vendas.metas.ver" },
  ].filter((i) => can(i.perm));
  const fixo = ["/vendas/auxiliares", "/vendas/devolucoes", "/vendas/garantia", "/vendas/vale-compras", "/vendas/comissoes", "/vendas/rotas-visita", "/vendas/crm-campo"].find((x) => path.startsWith(x));
  const atual = fixo ?? (items.find((i) => !["/vendas/auxiliares", "/vendas/devolucoes", "/vendas/garantia", "/vendas/vale-compras", "/vendas/comissoes", "/vendas/rotas-visita", "/vendas/crm-campo"].includes(i.value) && path.startsWith(i.value))?.value ?? items[0]?.value);
  return <Tabs className="reveal" items={items} value={atual} onChange={(v) => nav({ to: v })} />;
}

export const useSituacoesPedido = (etapa: Etapa, opcoes?: OpcoesAviso) =>
  useQuery({ ...opcoes, queryKey: ["situacoes-pedido", etapa], queryFn: () => api.call(api.client.GET("/situacoes-pedido", { params: { query: { etapa } } })), staleTime: 60_000 });
export const useMotivosPerda = () => useQuery({ queryKey: ["motivos-perda"], queryFn: () => api.call(api.client.GET("/motivos-perda")), staleTime: 60_000 });
export const useCanais = (opcoes?: OpcoesAviso) => useQuery({ ...opcoes, queryKey: ["canais-venda"], queryFn: () => api.call(api.client.GET("/canais-venda")), staleTime: 60_000 });
export const useConfigVendas = () => useQuery({ queryKey: ["vendas-config"], queryFn: () => api.call(api.client.GET("/vendas-config")), staleTime: 60_000 });

export { somaDias } from "../../lib/datas";

