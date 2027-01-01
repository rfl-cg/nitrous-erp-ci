import { useQuery } from "@tanstack/react-query";
import { escopoDe } from "../../lib/offline/armazem";
import { comCache } from "../../lib/offline/leituras";
import { api, useMe } from "../../lib/session";
import { CASAS_NA_TELA } from "./quantidade-regras";

/** As casas de quantidade de Configurações › Gerais para o Modo vendedor, guardadas no aparelho para sem sinal. Sem leitura valem 3. */
export function useCasasQtd(): number {
  const { data: me } = useMe();
  const e = me ? escopoDe(me) : undefined;
  const q = useQuery({
    queryKey: ["config-gerais"], // a mesma leitura (e o mesmo formato) de `useConfigGerais`
    enabled: !!e,
    retry: false,
    networkMode: "always",
    staleTime: 5 * 60_000,
    queryFn: () => comCache(e!, "config-gerais", () => api.call(api.client.GET("/configuracoes/gerais"))),
  });
  // sem a configuração vale o padrão: digitar quantidade não depende desta leitura
  if (q.isError && !q.data) return CASAS_NA_TELA;
  return Math.min(q.data?.casas_quantidades ?? CASAS_NA_TELA, CASAS_NA_TELA);
}
