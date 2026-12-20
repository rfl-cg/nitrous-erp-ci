import { useQuery } from "@tanstack/react-query";
import { api } from "./session";

export function useConfigGerais() {
  return useQuery({ queryKey: ["config-gerais"], queryFn: () => api.call(api.client.GET("/configuracoes/gerais")) });
}

export function useRegistrosPorPagina() {
  return useConfigGerais().data?.registros_por_pagina ?? 20;
}
