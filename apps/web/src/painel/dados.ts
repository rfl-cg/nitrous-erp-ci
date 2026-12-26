import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useMemo, useRef } from "react";
import { useMe } from "../lib/session";
import { painelApi, type PedidoWidget } from "./api";
import type { DadoWidget, Filtros, ItemLayout, WidgetDef } from "./tipos";

const TTL = 60_000; // o servidor guarda 30 s; no navegador vale 60 s (plano §5.2)
type Guardado = { t: number; dado: DadoWidget };
const cache = new Map<string, Guardado>();

const pedido = (i: ItemLayout): PedidoWidget => ({ uid: i.uid, tipo: i.tipo, opcoes: i.opcoes });
// TROCA-LOJA-62: a loja da sessão entra na chave: depois de trocar, o painel pergunta de novo em vez de mostrar o guardado.
const chave = (loja: string, f: Filtros, p: PedidoWidget) => JSON.stringify([loja, f, p.tipo, p.opcoes]);
// Onde o dado fica na resposta. Os modelos prontos repetem os uids com tipos diferentes (c1 é o fluxo no «Dono» e o ranking no
// «Gerente»): enquanto o novo carrega, o `keepPreviousData` não pode entregar a um widget o dado de outro tipo (NITROUS-WEB-2 e 3).
const lugar = (p: { uid: string; tipo: string }) => `${p.uid}:${p.tipo}`;

export type EstadoDados = {
  dados: Record<string, DadoWidget> | undefined;
  carregando: boolean;
  erro: boolean;
  atualizar: () => Promise<unknown>;
  /** Com um item, esquece antes o dado guardado dele: o corpo quebrou com um dado «ok», que o cache devolveria igual. */
  tentarDeNovo: (item?: ItemLayout) => Promise<unknown>;
};

/**
 * Uma ida ao servidor para todos os widgets que faltam (`POST /painel/dados`). Cada widget fica em cache por
 * (filtros, tipo, opções): trocar um só widget na edição busca só ele. Atualiza ao abrir, ao mudar filtro, ao voltar
 * para a aba (refetchOnWindowFocus) e no botão; sem atualização por tempo.
 */
export function useDadosPainel(filtros: Filtros, itens: ItemLayout[], defs: Map<string, WidgetDef>, ativo = true): EstadoDados {
  const qc = useQueryClient();
  const loja = useMe().data?.loja_atual.id ?? "";
  const forcar = useRef(false);
  // o tamanho e a ordem não mudam o dado: a chave leva só uid, tipo e opções
  const assinatura = useMemo(() => itens.map((i) => `${i.uid}:${i.tipo}:${JSON.stringify(i.opcoes)}`).join("|"), [itens]);
  const q = useQuery({
    queryKey: ["painel", "dados", filtros, assinatura, defs.size, loja],
    enabled: ativo && itens.length > 0,
    staleTime: TTL,
    refetchOnWindowFocus: true,
    // os números da loja anterior não seguram o lugar dos da nova
    placeholderData: (anterior, consulta) => (consulta?.queryKey[5] === loja ? keepPreviousData(anterior) : undefined),
    queryFn: async () => {
      const agora = Date.now(), pedidos = itens.map(pedido), falta: PedidoWidget[] = [];
      for (const p of pedidos) {
        const g = cache.get(chave(loja, filtros, p));
        if (forcar.current || !g || agora - g.t > TTL) falta.push(p);
      }
      forcar.current = false;
      if (falta.length) {
        const r = await painelApi.dados(filtros, falta, defs);
        for (const p of falta) {
          const dado: DadoWidget = r[p.uid] ?? { status: "erro", erro: "Sem resposta" };
          if (dado.status === "erro") cache.delete(chave(loja, filtros, p));
          else cache.set(chave(loja, filtros, p), { t: agora, dado });
          // widget com erro não fica em cache, mas entra nesta resposta para mostrar o «Tentar de novo»
          if (dado.status === "erro") cache.set(chave(loja, filtros, p) + "#erro", { t: agora, dado });
        }
      }
      const out: Record<string, DadoWidget> = {};
      for (const p of pedidos) out[lugar(p)] = cache.get(chave(loja, filtros, p))?.dado ?? cache.get(chave(loja, filtros, p) + "#erro")?.dado ?? { status: "erro", erro: "Sem resposta" };
      return out;
    },
  });
  const atualizar = useCallback(() => { forcar.current = true; return q.refetch(); }, [q]);
  const tentarDeNovo = useCallback(async (item?: ItemLayout) => {
    if (item) cache.delete(chave(loja, filtros, pedido(item)));
    await qc.invalidateQueries({ queryKey: ["painel", "dados"] });
  }, [qc, filtros, loja]);
  // por uid, só o que é do mesmo tipo do widget na tela; sem dado, o widget mostra o esqueleto
  const dados = useMemo(() => q.data && Object.fromEntries(itens.flatMap((i) => (q.data[lugar(i)] ? [[i.uid, q.data[lugar(i)]]] : []))), [q.data, itens]);
  return { dados, carregando: q.isFetching && !q.data, erro: q.isError, atualizar, tentarDeNovo };
}

export const useCatalogo = () => useQuery({ queryKey: ["painel", "catalogo"], queryFn: () => painelApi.catalogo(), staleTime: 5 * 60_000 });
export const useLayouts = () => useQuery({ queryKey: ["painel", "layouts"], queryFn: () => painelApi.layouts(), staleTime: 60_000 });
