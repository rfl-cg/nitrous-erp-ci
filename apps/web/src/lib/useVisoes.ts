// UX-04: visões salvas das listas (filtros, colunas e ordem), pessoais ou compartilhadas com a equipe.
// Um hook só para todas as listas; cada lista diz como juntar (captar) e como aplicar o que a visão guarda.
import type { Schemas } from "@nitrous/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { usePreferenciaUI } from "./preferencias-ui";
import { api } from "./session";

export type ConfigVisao = Schemas["ConfigVisaoLista"];
export type Visao = Schemas["VisaoLista"];
export type TelaVisao = Schemas["VisaoListaIn"]["tela"];

export function useVisoes(tela: TelaVisao) {
  const qc = useQueryClient();
  const chave = ["visoes", tela];
  const lista = useQuery({ queryKey: chave, queryFn: () => api.call(api.client.GET("/eu/visoes", { params: { query: { tela } } })), staleTime: 60_000, retry: false });
  const [prefs, definirPrefs] = usePreferenciaUI("visoes_padrao", { telas: {} });
  const recarregar = () => qc.invalidateQueries({ queryKey: chave });
  const salvar = useMutation({
    mutationFn: (v: { id?: string; nome: string; config: ConfigVisao; compartilhada: boolean }) => {
      const body = { tela, nome: v.nome, config: v.config, compartilhada: v.compartilhada };
      return v.id ? api.call(api.client.PUT("/eu/visoes/{id}", { params: { path: { id: v.id } }, body })) : api.call(api.client.POST("/eu/visoes", { body }));
    },
    onSuccess: recarregar,
  });
  const apagar = useMutation({ mutationFn: (id: string) => api.call(api.client.DELETE("/eu/visoes/{id}", { params: { path: { id } } })), onSuccess: recarregar });
  const padraoId = prefs.telas?.[tela] ?? null;
  const marcarPadrao = (id: string | null) => {
    const { [tela]: _fora, ...resto } = prefs.telas ?? {};
    definirPrefs({ telas: id ? { ...resto, [tela]: id } : resto });
  };
  return { visoes: lista.data ?? [], carregada: lista.isSuccess, indisponivel: lista.isError, salvar, apagar, padraoId, marcarPadrao };
}
