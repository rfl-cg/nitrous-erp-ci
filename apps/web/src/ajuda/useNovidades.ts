// CD-37: novidades publicadas pelo Nitrous para a empresa. Uma consulta só, usada pela marca de «não lida» (cabeçalho, gaveta e conta
// no celular) e pela lista da Ajuda. O acesso de suporte não consulta nem marca.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { api, comRenovacao, useMe } from "../lib/session";

const CHAVE = ["novidades"] as const;

export function useNovidades() {
  const { data: me } = useMe();
  const qc = useQueryClient();
  // erro-silencioso: conteúdo opcional do Nitrous; sem resposta não há marca nem lista e a tela segue normal
  const { data } = useQuery({
    queryKey: CHAVE,
    enabled: !!me && !me.suporte,
    queryFn: () => comRenovacao(() => api.call(api.client.GET("/conta/novidades"))),
    staleTime: 5 * 60_000,
    refetchInterval: 15 * 60_000,
    retry: false,
  });
  const marcarLida = async (id: string) => {
    try {
      await api.call(api.client.POST("/conta/novidades/{id}/lida", { params: { path: { id } } }));
    } catch {
      return; // melhor-esforço: sem a gravação, a novidade segue como não lida e é marcada na próxima abertura
    }
    qc.setQueryData<typeof data>(CHAVE, (d) => d && { itens: d.itens.map((n) => (n.id === id ? { ...n, lida: true } : n)), nao_lidas: d.itens.filter((n) => !n.lida && n.id !== id).length });
  };
  return { itens: data?.itens ?? [], naoLidas: data?.nao_lidas ?? 0, marcarLida };
}

export const rotuloNaoLidas = (n: number) => (n === 1 ? "1 não lida" : `${n} não lidas`);
