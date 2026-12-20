import { useCallback, useEffect, useRef, type PointerEvent } from "react";

/**
 * Depois do "segurar", o navegador ainda pode mandar o clique do fim do gesto, e ele cai no que estiver sob o dedo
 * naquela hora (a prévia que acabou de abrir, com o botão «Abrir»), não em quem foi segurado. Engole só esse clique;
 * um toque novo ou uma tecla desarmam.
 */
function engolirCliqueDoGesto() {
  const desarma = () => {
    window.removeEventListener("click", engole, true);
    window.removeEventListener("pointerdown", desarma, true);
    window.removeEventListener("keydown", desarma, true);
  };
  const engole = (e: Event) => {
    e.preventDefault();
    e.stopPropagation();
    desarma();
  };
  window.addEventListener("click", engole, true);
  window.addEventListener("pointerdown", desarma, true);
  window.addEventListener("keydown", desarma, true);
}

/**
 * Segurar com o dedo ou a caneta (~450 ms; o mouse não conta). Devolve, para cada alvo, os manipuladores de ponteiro:
 * arrastar mais de 8 px (rolar a página), soltar ou sair cancela. O clique do fim do gesto é engolido.
 */
export function useSegurar() {
  const s = useRef<{ t: number | undefined; x: number; y: number }>({ t: undefined, x: 0, y: 0 });
  const soltar = useCallback(() => window.clearTimeout(s.current.t), []);
  useEffect(() => soltar, [soltar]);
  return (aoSegurar: () => void) => ({
    onPointerDown: (e: PointerEvent) => {
      if (e.pointerType === "mouse") return;
      s.current.x = e.clientX;
      s.current.y = e.clientY;
      soltar();
      s.current.t = window.setTimeout(() => {
        engolirCliqueDoGesto();
        aoSegurar();
      }, 450);
    },
    // o mouse em cima do alvo sempre se mexe um pouco: só o dedo/caneta cancela
    onPointerMove: (e: PointerEvent) => {
      if (e.pointerType !== "mouse" && Math.hypot(e.clientX - s.current.x, e.clientY - s.current.y) > 8) soltar();
    },
    onPointerUp: soltar,
    onPointerCancel: soltar,
    onPointerLeave: soltar,
  });
}
