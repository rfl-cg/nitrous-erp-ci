import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";

/**
 * Troca de ícone (prévia design/icon-swap-preview.html): os dois ícones ficam empilhados e
 * animam só com transform + opacity (CSS em styles.css, `.icon-swap`). O ícone que sai fica
 * aria-hidden; o rótulo do botão continua sendo o do botão.
 */
export function IconSwap({ a, b, on }: { a: ReactNode; b: ReactNode; on: boolean }) {
  return (
    <span className="icon-swap" data-state={on ? "b" : "a"}>
      <span className="t-icon" data-icon="a" aria-hidden="true">{a}</span>
      <span className="t-icon" data-icon="b" aria-hidden="true">{b}</span>
    </span>
  );
}

/** Estado "copiado" que volta sozinho depois de `ms` (padrão 1,2 s). */
export function useCopiado(ms = 1200): [boolean, () => void] {
  const [copiado, setCopiado] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);
  const marcar = useCallback(() => {
    clearTimeout(timer.current);
    setCopiado(true);
    timer.current = setTimeout(() => setCopiado(false), ms);
  }, [ms]);
  return [copiado, marcar];
}
