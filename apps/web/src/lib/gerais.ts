import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import { brlUnit } from "./format";
import { qtd } from "./numeros";
import { api } from "./session";

export function useConfigGerais() {
  return useQuery({ queryKey: ["config-gerais"], queryFn: () => api.call(api.client.GET("/configuracoes/gerais")) });
}

export function useRegistrosPorPagina() {
  return useConfigGerais().data?.registros_por_pagina ?? 20;
}

/** UX-20: formatadores de leitura e impressão ligados às casas de Configurações › Gerais (sem a configuração carregada: 2 e 3, como sempre). */
export type FormatosGerais = { valorUnit: (v: number | string | null | undefined) => string; qtd: (v: number | string | null | undefined) => string };
export const FORMATOS_PADRAO: FormatosGerais = { valorUnit: (v) => brlUnit(v, 2), qtd: (v) => qtd(v, 3) };
export function useFormatosGerais(): FormatosGerais {
  const g = useConfigGerais().data;
  const cv = g?.casas_valores ?? 2;
  const cq = g?.casas_quantidades ?? 3;
  return useMemo(() => ({ valorUnit: (v) => brlUnit(v, cv), qtd: (v) => qtd(v, cq) }), [cv, cq]);
}
