import { keepPreviousData, useInfiniteQuery, type QueryKey } from "@tanstack/react-query";
import { useMemo } from "react";
import { useModoUI } from "../shell/modo-ui";

// PAG-01: lista da API paginada de verdade no toque (celular e tablet) e igual a sempre no computador.
// - toque: `POR_PAGINA` linhas por chamada e «Carregar mais» (`CarregarMais`, em ui/ListaCartoes) pede a página seguinte;
// - computador: uma chamada só com `POR_PAGINA_DESKTOP` (como era antes), sem botão;
// - `porPagina` fixo (relatórios): pagina em qualquer modo, com esse tamanho.
// `data` vem no formato da primeira página (total, soma, situações…) com `items` de todas as páginas carregadas
// (quando a resposta tem `items`), então a tela lê `lista.data?.items` e `lista.data?.total` como lia com `useQuery`.
// `paginas` traz as páginas cruas, para respostas em blocos (relatórios).

export const POR_PAGINA = 30;
export const POR_PAGINA_DESKTOP = 200;

type Pagina = { total: number; page: number };
type Opcoes = { /** não busca enquanto falso (tela que só consulta depois de um filtro) */ enabled?: boolean; /** pagina sempre, neste tamanho, em qualquer modo (relatórios) */ porPagina?: number; retry?: false; /** recarrega as páginas carregadas a cada N ms (fila que muda sozinha) */ refetchInterval?: number; /** mantém a lista na tela enquanto a busca nova chega, mesmo com `porPagina` fixo */ manterAnterior?: boolean };

export function useListaPaginada<R extends Pagina>(chave: QueryKey, buscar: (page: number, porPagina: number) => Promise<R>, { porPagina: fixo, retry, enabled, refetchInterval, manterAnterior }: Opcoes = {}) {
  const toque = useModoUI() !== "desktop";
  const paginar = fixo !== undefined || toque;
  const porPagina = fixo ?? (toque ? POR_PAGINA : POR_PAGINA_DESKTOP);
  const q = useInfiniteQuery({
    queryKey: [...chave, porPagina],
    initialPageParam: 1,
    // no computador a primeira chamada já traz até 200 linhas e não há botão (comportamento de antes)
    getNextPageParam: (ultima: R) => (paginar && ultima.page * porPagina < ultima.total ? ultima.page + 1 : undefined),
    queryFn: ({ pageParam }) => buscar(pageParam, porPagina),
    placeholderData: (manterAnterior ?? fixo === undefined) ? keepPreviousData : undefined, // relatórios (tamanho fixo) sempre mostraram o carregando
    // `retry: undefined` apagaria a regra do query-client (não repetir erro com status) e cairia nas 3 tentativas do TanStack:
    // o 500 era repetido e a lista nunca mostrava o erro (ROB-20). Só passa quando quem chama pediu.
    ...(retry === undefined ? {} : { retry }),
    enabled,
    refetchInterval,
  });
  const paginas = q.data?.pages;
  const data = useMemo(() => {
    if (!paginas?.length) return undefined;
    const primeira = paginas[0] as R & { items?: { id?: string }[] };
    if (!Array.isArray(primeira.items)) return primeira as R;
    // O `id` só é conferido nas respostas com `items` (listas); relatórios (`itens`/`blocos`) saem como vieram.
    // Paginação por deslocamento: se uma linha entra ou sai enquanto as páginas são recarregadas, uma linha pode vir
    // duas vezes (tira-se a repetida pelo `id`, ficando a primeira) ou, no sentido contrário, uma pode ficar de fora até
    // o próximo recarregamento da lista.
    const vistos = new Set<string>();
    const items = (paginas as (R & { items: { id?: string }[] })[]).flatMap((p) => p.items).filter((it) => {
      if (it?.id === undefined) return true;
      if (vistos.has(it.id)) return false;
      vistos.add(it.id);
      return true;
    });
    return { ...primeira, items } as R;
  }, [paginas]);
  const carregados = (data as { items?: unknown[] } | undefined)?.items?.length ?? 0;
  return { ...q, data, paginas: paginas ?? [], porPagina, carregados };
}
