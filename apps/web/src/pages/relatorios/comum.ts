import type { Schemas } from "@nitrous/api-client";
import { useQuery } from "@tanstack/react-query";
import { api } from "../../lib/session";
import "./relatorios.css";

export type RelatorioInfo = Schemas["RelatorioInfo"];
export type RelatorioColuna = Schemas["RelatorioColuna"];

/** Grupos do hub, na ordem do menu. */
export const GRUPOS: { id: RelatorioInfo["grupo"]; nome: string }[] = [
  { id: "cadastros", nome: "Cadastros" },
  { id: "vendas", nome: "Vendas" },
  { id: "estoque", nome: "Estoque" },
  { id: "financeiro", nome: "Financeiro" },
  { id: "fiscal", nome: "Fiscal" },
  { id: "logs", nome: "Logs do sistema" },
];

export const nomeGrupo = (id: string) => GRUPOS.find((g) => g.id === id)?.nome ?? id;

/**
 * Catálogo: só o que o usuário pode ver (a API já filtra por permissão). Quem usa trata o erro com `opcoesFalharam(cat)`
 * (TD-ERRO-LISTAS-e): sem catálogo e sem cópia em cache, o hub, o grupo e a tela do relatório mostram o erro com «Tentar de novo»
 * em vez de «Nenhum relatório disponível» ou «Relatório não encontrado». Sem permissão (403) segue como antes.
 */
export function useCatalogo() {
  return useQuery({
    queryKey: ["relatorios", "catalogo"],
    queryFn: () => api.call(api.client.GET("/relatorios")),
    staleTime: 60_000,
  });
}
