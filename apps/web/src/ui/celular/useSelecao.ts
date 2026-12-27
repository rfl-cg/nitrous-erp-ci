// O estado da seleção de linhas (contas em `selecao.ts`).
import { useMemo, useState } from "react";
import { SEM_SELECAO, alternar, alternarTodos, entrar, type EstadoSelecao } from "./selecao";

export function useSelecao() {
  const [estado, setEstado] = useState<EstadoSelecao>(SEM_SELECAO);
  const acoes = useMemo(
    () => ({
      entrar: (id?: string) => setEstado(entrar(id)),
      sair: () => setEstado(SEM_SELECAO),
      alternar: (id: string) => setEstado((e) => alternar(e, id)),
      alternarTodos: (ids: readonly string[]) => setEstado((e) => alternarTodos(e, ids)),
    }),
    [],
  );
  return {
    ...estado,
    ...acoes,
    /** O que a `Linha` recebe em `selecao`: nada fora do modo. */
    daLinha: (id: string) => (estado.ativa ? { marcada: estado.marcados.has(id), alternar: () => acoes.alternar(id) } : undefined),
  };
}
