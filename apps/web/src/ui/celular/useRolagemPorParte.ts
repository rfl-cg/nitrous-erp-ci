// Cada etapa (Passos) ou aba (FormularioPartes) guarda a própria rolagem: a que ainda não se viu começa no alto e a que já
// se viu volta onde estava. Todas dividem a rolagem da página, então a posição é guardada antes de trocar.
import { useLayoutEffect, useRef } from "react";

/** Devolve o «guardar», que a tela chama ANTES de trocar a parte à vista. */
export function useRolagemPorParte(parte: string) {
  const posicoes = useRef(new Map<string, number>());
  const anterior = useRef(parte);
  useLayoutEffect(() => {
    if (anterior.current === parte) return;
    anterior.current = parte;
    window.scrollTo(0, posicoes.current.get(parte) ?? 0);
  }, [parte]);
  return () => void posicoes.current.set(anterior.current, window.scrollY);
}
