import { useLayoutEffect, useRef } from "react";
import { colocarIndicador } from "./indicador";

/**
 * Indicador que desliza até o item atual de uma barra (RV-04: barra inferior do Modo vendedor; no tablet, o trilho lateral).
 * Fica dentro da barra, que precisa ser posicionada; o item atual é o filho que casa com `seletor`.
 * Reposiciona quando `chave` muda (a rota) e, sem animar, quando a barra muda de tamanho (girar o aparelho).
 */
export function IndicadorBarra({ chave, seletor, className }: { chave: string; seletor: string; className: string }) {
  const ref = useRef<HTMLSpanElement>(null);
  useLayoutEffect(() => {
    const ind = ref.current;
    colocarIndicador(ind, ind?.parentElement?.querySelector<HTMLElement>(seletor) ?? null, true, true);
  }, [chave, seletor]);
  useLayoutEffect(() => {
    const barra = ref.current?.parentElement;
    if (!barra || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(() => colocarIndicador(ref.current, barra.querySelector<HTMLElement>(seletor), false, true));
    ro.observe(barra);
    return () => ro.disconnect();
  }, [seletor]);
  return <span ref={ref} className={className} aria-hidden="true" />;
}
