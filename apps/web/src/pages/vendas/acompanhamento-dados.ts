// Consultas e constantes compartilhadas de Vendas › Entregas › Acompanhamento (`/vendas/entregas/acompanhamento`).
// Usados por `AcompanhamentoEntregas.tsx` (computador/tablet) e `AcompanhamentoEntregasCelular.tsx` (celular, CEL-07).
import type { Schemas } from "@nitrous/api-client";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "../../lib/session";
import type { PinoMapa } from "../../ui/Mapa";
import { useToast } from "../../ui/ui";

export type AcompanhamentoDados = Schemas["Acompanhamento"];
export type CargaAcomp = Schemas["CargaAcompanhamento"];

export const TOM_ACOMP: Record<string, PinoMapa["tom"]> = { entregue: "feito", nao_entregue: "cont", chegou: "agora" };
export const LEGENDA_ACOMP: [string, string][] = [["Entregue", "feito"], ["No local", "agora"], ["Não entregue", "cont"], ["A entregar", "pend"]];

export function atrasoTexto(min: number | null | undefined): string {
  if (min == null) return "";
  if (Math.abs(min) < 5) return "no horário";
  return min > 0 ? `${min} min de atraso` : `${-min} min adiantada`;
}

export const useAcompanhamentoQuery = (dia: string) =>
  useQuery({
    queryKey: ["/entregas/acompanhamento", dia],
    queryFn: () => api.call(api.client.GET("/entregas/acompanhamento", { params: { query: { dia } } })),
    placeholderData: keepPreviousData,
    refetchInterval: 30_000,
    refetchOnWindowFocus: true,
  });

export const useAvisosEntregasQuery = () =>
  useQuery({ queryKey: ["/entregas/acompanhamento/avisos"], queryFn: () => api.call(api.client.GET("/entregas/acompanhamento/avisos")) });

export function useSalvarAvisosEntregas(onFechar: () => void) {
  const toast = useToast();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { saida_ativo: boolean; saida_texto: string; entregue_ativo: boolean; entregue_texto: string }) =>
      api.call(api.client.PUT("/entregas/acompanhamento/avisos", { body })),
    onSuccess: () => {
      toast("Avisos salvos");
      void qc.invalidateQueries({ queryKey: ["/entregas/acompanhamento/avisos"] });
      onFechar();
    },
    onError: (e) => toast((e as Error).message || "Não foi possível salvar.", "erro"),
  });
}
