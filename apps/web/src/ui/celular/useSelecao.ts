// O estado da seleção de linhas (contas em `selecao.ts`).
import { useId, useMemo } from "react";
import { useEstadoDaTela } from "../../lib/estado-da-tela";
import { SEM_SELECAO, alternar, alternarTodos, entrar, type EstadoSelecao } from "./selecao";

/** `chave` guarda a seleção no estado da tela, para a troca de vista (aparelho girado) não a perder. */
export function useSelecao(chave?: string) {
  const id = useId();
  const [estado, setEstado] = useEstadoDaTela<EstadoSelecao>(chave ?? `selecao:${id}`, SEM_SELECAO);
  const acoes = useMemo(
    () => ({
      entrar: (id?: string) => setEstado(entrar(id)),
      sair: () => setEstado(SEM_SELECAO),
      alternar: (id: string) => setEstado((e) => alternar(e, id)),
      alternarTodos: (ids: readonly string[]) => setEstado((e) => alternarTodos(e, ids)),
    }),
    [setEstado],
  );
  return {
    ...estado,
    ...acoes,
    /** O que a `Linha` recebe em `selecao`: nada fora do modo. */
    daLinha: (id: string) => (estado.ativa ? { marcada: estado.marcados.has(id), alternar: () => acoes.alternar(id) } : undefined),
  };
}
