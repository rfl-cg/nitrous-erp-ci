import { useQuery } from "@tanstack/react-query";
import { api } from "../../lib/session";

/** Recursos da NF-e que a empresa liga (nota-55): veículo/retenções e regras por NCM. Nascem desligados. */
export function useRecursosNFe(opcoes: { enabled?: boolean } = {}) {
  return useQuery({ queryKey: ["fiscal-recursos-nfe"], enabled: opcoes.enabled, queryFn: () => api.call(api.client.GET("/fiscal/recursos-nfe", {})) });
}
