import { useQuery } from "@tanstack/react-query";
import { api } from "../../lib/session";

export const desfazimentoAtivo = (x?: { status: string }) => x?.status === "pendente" || x?.status === "executando";

/** Últimas operações de «Desfazer a importação»: a tela de migração consulta para não iniciar as duas ao mesmo tempo. */
export function useDesfazimentos() {
  const q = useQuery({
    queryKey: ["gc-desfazimentos"],
    queryFn: () => api.call(api.client.GET("/migracao-gestaoclick/api/desfazimentos")),
    refetchInterval: (x) => (Array.isArray(x.state.data) && desfazimentoAtivo(x.state.data[0]) ? 1500 : false),
  });
  return Array.isArray(q.data) ? q.data : [];
}
