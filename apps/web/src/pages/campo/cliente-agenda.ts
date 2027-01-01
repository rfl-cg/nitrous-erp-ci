// Lista de cadastros em ordem de agenda (CEL-04), a fonte da `ListaAZ`: o índice por letra e as páginas do servidor pedidas pela posição
// que está na tela (`sort=agenda`); sem sinal, a carteira guardada no aparelho (`consultarClientes`, mesmas chaves do pedido).
// Sem interface, para a escolha do cliente no pedido poder usar a mesma fonte.
import type { Schemas } from "@nitrous/api-client";
import { keepPreviousData, useQueries, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { escopoDe } from "../../lib/offline/armazem";
import { api, session, useMe } from "../../lib/session";
import type { FonteAZ } from "../../ui/celular/az";
import type { ConsultaComErro } from "../../ui/ErroCarregar";
import { consultarClientes } from "./clientes-local";
import type { TipoPessoaRota } from "../cadastros/comum";

export const POR_PAGINA_AGENDA = 100;

export type FiltrosAgenda = Record<string, string | number | boolean>;
export type PessoaDaLista = Schemas["PessoaResumo"];

export type Agenda = {
  fonte: FonteAZ<PessoaDaLista>;
  /** O índice por letra: dá o carregando e o erro da lista inteira. */
  letras: ConsultaComErro;
  total: number | undefined;
  /** Página que falhou com a lista na tela: `refetch` busca de novo só as que falharam. */
  falha: ConsultaComErro | null;
  /** As pessoas das páginas já carregadas, na ordem em que foram pedidas. */
  itens: PessoaDaLista[];
};

/** `ligada` falso: nada é pedido (a tela está na busca ou em outra ordem). */
export function useAgendaDoServidor(rota: TipoPessoaRota, filtros: FiltrosAgenda, ligada: boolean): Agenda {
  const chave = `${rota}:${JSON.stringify(filtros)}`;
  const [pedidas, setPedidas] = useState({ chave, numeros: [1] });
  const numeros = pedidas.chave === chave ? pedidas.numeros : [1];
  // `networkMode: "always"`: sem sinal a consulta falha (e a tela passa para o aparelho) em vez de ficar em pausa
  // erro-silencioso: devolve a consulta; a `ListaAZ` mostra o erro
  const letras = useQuery({
    queryKey: [rota, "letras", filtros],
    enabled: ligada,
    networkMode: "always",
    placeholderData: keepPreviousData,
    queryFn: () => api.call(api.client.GET(`/${rota}/letras` as "/clientes/letras", { params: { query: filtros as never } })),
  });
  const paginas = useQueries({
    queries: numeros.map((page) => ({
      queryKey: [rota, "agenda", filtros, page],
      enabled: ligada,
      networkMode: "always" as const,
      queryFn: () => api.call(api.client.GET(`/${rota}` as "/clientes", { params: { query: { ...filtros, sort: "agenda", page, per_page: POR_PAGINA_AGENDA } as never } })),
    })),
  });
  const falharam = paginas.filter((p) => p.isError && !p.data);
  return {
    letras,
    total: letras.data?.total,
    itens: paginas.flatMap((p) => p.data?.items ?? []),
    falha: falharam.length ? { isLoading: false, isError: true, data: true, error: falharam[0].error, refetch: () => falharam.forEach((p) => void p.refetch()) } : null,
    fonte: {
      letras: letras.data?.letras ?? [],
      item: (i) => paginas[numeros.indexOf(Math.floor(i / POR_PAGINA_AGENDA) + 1)]?.data?.items?.[i % POR_PAGINA_AGENDA],
      precisa: (de, ate) => {
        const novas: number[] = [];
        for (let n = Math.floor(de / POR_PAGINA_AGENDA) + 1; n <= Math.floor((ate - 1) / POR_PAGINA_AGENDA) + 1; n++) if (!numeros.includes(n)) novas.push(n);
        if (novas.length) setPedidas({ chave, numeros: [...numeros, ...novas] });
      },
    },
  };
}

/** Os clientes guardados no aparelho (a carteira do vendedor) e os cadastrados sem sinal. */
export function useCarteiraDoAparelho(ligada: boolean) {
  const me = useMe().data;
  return useQuery({
    queryKey: ["clientes", "campo", "aparelho", me?.user_id, me?.loja_atual.id],
    enabled: ligada && !!me && !session.suporte,
    networkMode: "always",
    queryFn: () => consultarClientes(escopoDe(me!), { termo: "", page: 1, per_page: 20000 }),
  });
}
