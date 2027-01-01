import { useRef } from "react";
import { novoId } from "./id";

/** Para editores que acrescentam ao fim e removem em qualquer posição.
 * As chaves ficam fora dos dados, inclusive em listas de strings. */
export function useLinhasComId() {
  const ids = useRef<string[]>([]);
  return {
    chave(i: number) {
      return (ids.current[i] ??= novoId());
    },
    remover<T>(linhas: T[], i: number) {
      ids.current.splice(i, 1);
      return linhas.filter((_, j) => j !== i);
    },
  };
}
