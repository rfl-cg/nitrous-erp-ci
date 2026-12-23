// CRM de campo, fase 3 (oportunidades): tipos e leituras compartilhados pelo Modo vendedor (celular) e por Vendas › CRM de campo (computador).
// A oportunidade é um negócio em negociação, separado do pedido: só vira pedido quando o vendedor usa «Gerar pedido» (o orçamento de sempre).
import type { Schemas } from "@nitrous/api-client";
import { useQuery } from "@tanstack/react-query";
import { fmtDiaISO, hojeISO } from "../../lib/datas";
import { api } from "../../lib/session";

export type Oport = Schemas["Oportunidade"];
export type EtapaOport = Schemas["EtapaOport"];
export type ResumoOport = Schemas["ResumoOportunidades"];

export const useEtapasOport = () => useQuery({ queryKey: ["crm", "oport", "etapas"], staleTime: 30_000, queryFn: () => api.call(api.client.GET("/crm-campo/oportunidade-etapas")) });
export const useResumoOport = (vendedor?: string) => useQuery({ queryKey: ["crm", "oport", "resumo", vendedor ?? ""], staleTime: 15_000, queryFn: () => api.call(api.client.GET("/crm-campo/oportunidades/resumo", { params: { query: { vendedor_id: vendedor || undefined } } })) });
/** A lista de oportunidades do vendedor (ou de um cliente): a mesma leitura da tela de Oportunidades e do «Hoje» do Modo vendedor. */
export const buscarOportunidades = (vendedor?: string, cliente?: string, campo?: string[]) =>
  api.call(api.client.GET("/crm-campo/oportunidades", { params: { query: { vendedor_id: vendedor || undefined, cliente_id: cliente || undefined, campo, per_page: 200 } } }));
export const useOportunidades = (vendedor?: string, cliente?: string, campo?: string[]) =>
  useQuery({ queryKey: ["crm", "oport", "lista", vendedor ?? "", cliente ?? "", campo ?? []], staleTime: 15_000, queryFn: () => buscarOportunidades(vendedor, cliente, campo) });
export const useMotivosPerda = () => useQuery({ queryKey: ["crm", "oport", "motivos"], staleTime: 60_000, queryFn: () => api.call(api.client.GET("/crm-campo/oportunidade-motivos")) });


/** «Retorno 20/11 · em 3 dias» ou «Ação vencida há 2 dias»: o que o cartão diz sobre a próxima ação. */
export function textoProxima(o: Pick<Oport, "proxima_acao" | "proxima_acao_em" | "previsao">): string {
  const alvo = o.proxima_acao_em ?? o.previsao;
  if (!alvo) return o.proxima_acao || "Sem próxima ação";
  const dias = Math.round((new Date(`${alvo}T12:00:00`).getTime() - new Date(`${hojeISO()}T12:00:00`).getTime()) / 86_400_000);
  const rotulo = o.proxima_acao_em ? (o.proxima_acao || "Próxima ação") : "Previsão";
  const quando = dias === 0 ? "hoje" : dias === 1 ? "amanhã" : dias === -1 ? "venceu ontem" : dias < 0 ? `venceu há ${-dias} dias` : `em ${dias} dias`;
  return `${rotulo} ${fmtDiaISO(alvo).slice(0, 5)} · ${quando}`;
}
