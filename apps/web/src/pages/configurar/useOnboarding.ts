import type { Schemas } from "@nitrous/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "../../lib/session";
import { estadoDaLista } from "../../ui/ErroCarregar";

export type StatusOnboarding = Schemas["StatusOnboarding"];
export type PassoOnboarding = Schemas["PassoOnboarding"];
/** Ids fechados do servidor (`PUT /onboarding/passos/{passo}`). */
export type IdPasso = "ola" | "cnpj" | "segmento" | "lojas" | "marca" | "dados" | "receber" | "notas" | "equipe" | "conectar" | "proteger" | "bolso" | "tour" | "pronto";
export type EstadoPasso = PassoOnboarding["estado"];

export const ONB_KEY = ["onboarding"] as const;

/** O andamento da configuração vem do servidor (por empresa e por pessoa): vale em qualquer aparelho. */
export function useOnboarding(enabled = true) {
  return useQuery({ queryKey: ONB_KEY, enabled, queryFn: () => api.call(api.client.GET("/onboarding")) });
}

/**
 * O andamento não veio e não há cópia em cache (TD-ERRO-LISTAS-e): a tela mostra o erro com «Tentar de novo» no lugar do passo, sem
 * trocar o `?passo=` da URL; ao tentar de novo, a pessoa volta ao mesmo passo (antes a tela girava para sempre).
 */
export const onboardingFalhou = (q: ReturnType<typeof useOnboarding>) => estadoDaLista(q, false) === "erro";

export function useMarcarPasso() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ passo, estado }: { passo: IdPasso; estado: EstadoPasso }) =>
      api.call(api.client.PUT("/onboarding/passos/{passo}", { params: { path: { passo } }, body: { estado } })),
    onSuccess: (s) => qc.setQueryData(ONB_KEY, s),
  });
}
