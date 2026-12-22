// DUP-57: realce que some sozinho («a linha acabou de chegar», «campo recém-preenchido») num lugar só. Antes eram 5
// `setTimeout` soltos: sem limpar ao desmontar e, num segundo realce antes do fim do primeiro, o timer velho apagava o novo.
// Padrão do `useCopiado` (ui/IconSwap.tsx). A duração fica com quem chama e tem de ser a da animação CSS (`.chegou`, `.filled`).
import { useEffect, useRef, useState } from "react";

/** Liga um valor e o devolve a `vazio` depois de `ms`; ligar de novo cancela o timer anterior. Puro (testável com relógio falso). */
export function criarRealce<T>(aplicar: (v: T) => void, vazio: T, ms: number) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const cancelar = () => clearTimeout(timer);
  return {
    ligar(v: T) {
      cancelar();
      aplicar(v);
      timer = setTimeout(() => aplicar(vazio), ms);
    },
    cancelar,
  };
}

/** `[valor, realçar]`: `realçar(v)` liga `v` e, depois de `ms`, volta a `vazio`. Desmontar cancela o timer pendente. */
export function useRealce<T>(vazio: T, ms: number): [T, (valor: T) => void] {
  const [valor, setValor] = useState<T>(vazio);
  const ctl = useRef<ReturnType<typeof criarRealce<T>>>(undefined);
  // `vazio` costuma ser literal novo a cada render (`new Set()`): o controlador guarda o primeiro, que serve.
  ctl.current ??= criarRealce(setValor, vazio, ms);
  useEffect(() => () => ctl.current?.cancelar(), []);
  return [valor, ctl.current.ligar];
}
