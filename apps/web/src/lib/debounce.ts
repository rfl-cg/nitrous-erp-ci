import { useEffect, useMemo, useState, type Dispatch, type SetStateAction } from "react";

/** Agenda `aplicar(valor)` para daqui a `ms` e devolve o cancelamento (a lógica pura do atraso, testada em node sem React). */
export function agendarAtraso<T>(valor: T, ms: number, aplicar: (v: T) => void): () => void {
  const t = setTimeout(() => aplicar(valor), ms);
  return () => clearTimeout(t);
}

/**
 * Núcleo único do atraso de digitação: o valor só muda depois de ficar parado por `ms`.
 * O estado inicial é o próprio valor (sem atraso na montagem) e o timer é cancelado a cada mudança e ao desmontar.
 * `Object.is` na entrada: voltar ao valor anterior antes do prazo não dispara nova atualização.
 */
function useAtrasado<T>(valor: T, ms: number): T {
  const [atual, setAtual] = useState(valor);
  useEffect(() => agendarAtraso(valor, ms, setAtual), [valor, ms]);
  return atual;
}

/** Devolve o valor escalar (texto, número, booleano) só depois de ele ficar parado por `ms`, para não consultar a API a cada tecla. Tratamento como `texto.trim()` vai no argumento. */
export function useDebouncedValor<T>(valor: T, ms: number): T {
  return useAtrasado(valor, ms);
}

/** Igual ao `useDebouncedValor`, para um objeto que pode ser novo a cada render: compara pelo conteúdo (JSON). */
export function useDebounced<T extends Record<string, unknown>>(valor: T, ms: number): T {
  const chave = JSON.stringify(valor);
  const estavel = useMemo(() => JSON.parse(chave) as T, [chave]);
  return useAtrasado(estavel, ms);
}

/**
 * Página de uma lista que volta a 1 quando `valorAtrasado` (a busca já atrasada) muda. O reinício acontece durante o render
 * (padrão «ajustar estado ao receber nova prop» do React), então não há consulta com (busca nova, página velha) antes da página 1.
 */
export function usePaginaQueReinicia<T>(valorAtrasado: T): [number, Dispatch<SetStateAction<number>>] {
  const [page, setPage] = useState(1);
  const [anterior, setAnterior] = useState(valorAtrasado);
  if (!Object.is(anterior, valorAtrasado)) {
    setAnterior(valorAtrasado);
    setPage(1);
  }
  return [page, setPage];
}

/** Parte pura de `useBuscaNoFiltro`: devolve o mesmo objeto quando o filtro já tem esse texto (não dispara novo render nem nova consulta). */
export function filtroComBusca<F extends { q: string }>(filtro: F, q: string): F {
  return filtro.q === q ? filtro : { ...filtro, q };
}

/**
 * A busca digitada de uma lista: espera o texto parar por `ms` e, quando ele muda, grava no filtro (`q`) e volta à página 1.
 * É o efeito que `PessoasLista`, `ItensLista` e `Movimentacoes` repetiam igual (o filtro de texto e a página seguem a busca atrasada).
 */
export function useBuscaNoFiltro<F extends { q: string }>(q: string, setF: Dispatch<SetStateAction<F>>, setPage: Dispatch<SetStateAction<number>>, ms = 250): void {
  const qAtrasada = useDebouncedValor(q, ms);
  useEffect(() => {
    setF((x) => filtroComBusca(x, qAtrasada));
    setPage(1);
  }, [qAtrasada, setF, setPage]);
}
