import { useQuery } from "@tanstack/react-query";
import { useCallback, useMemo } from "react";
import { api, useCan } from "../lib/session";
import type { Sub } from "./modules";
import { permissoesForaDoPlano, servicoDoItem } from "./servicos-regras";

export const servicosQuery = {
  queryKey: ["conta-servicos"] as const,
  queryFn: () => api.call(api.client.GET("/conta/servicos")),
  staleTime: 60_000,
};

/** SAAS-03: o que o menu precisa saber. Sem resposta do servidor nada é marcado; quem recusa a gravação é a API. */
export function useServicos() {
  const can = useCan();
  // erro-silencioso: marca de menu; sem resposta as telas seguem iguais e a API continua recusando o que não é do plano
  const { data } = useQuery({ ...servicosQuery, retry: false });
  const fora = useMemo(() => permissoesForaDoPlano(data), [data]);
  /** Código do serviço que trava a entrada, ou undefined. */
  const travaDe = useCallback((item: Pick<Sub, "perm">) => servicoDoItem(fora, can, item), [fora, can]);
  return { dados: data, fora, travaDe };
}
