import { useEffect, type ReactNode } from "react";
import { criarArmazem, useArmazem } from "../../lib/store-externo";
import { emCss } from "../../lib/tamanho-tela";

// Dica de valores: um só elemento para o painel inteiro. Mouse: passa por cima. Toque: tocar no ponto.
// Só `transform` e `opacity` mudam; nada de depender de hover (no toque o toque mostra, o toque fora esconde).
type Estado = { conteudo: ReactNode; x: number; y: number } | null;
const armazem = criarArmazem<Estado>(null);

export function mostrarDica(conteudo: ReactNode, x: number, y: number) {
  armazem.definir({ conteudo, x, y });
}
export function esconderDica() {
  armazem.definir(null);
}

/** Props para espalhar no elemento que mostra a dica. Mouse e toque. */
export function dicaProps(conteudo: ReactNode) {
  return {
    "data-dica": "",
    onPointerMove: (e: React.PointerEvent) => { if (e.pointerType === "mouse") mostrarDica(conteudo, e.clientX, e.clientY); },
    onPointerLeave: (e: React.PointerEvent) => { if (e.pointerType === "mouse") esconderDica(); },
    onPointerDown: (e: React.PointerEvent) => { if (e.pointerType !== "mouse") mostrarDica(conteudo, e.clientX, e.clientY); },
  };
}

export function DicaHost() {
  const e = useArmazem(armazem);
  useEffect(() => {
    const fora = (ev: PointerEvent) => { if (ev.pointerType !== "mouse" && !(ev.target as Element | null)?.closest?.("[data-dica]")) esconderDica(); };
    document.addEventListener("pointerdown", fora, true);
    document.addEventListener("scroll", esconderDica, { passive: true, capture: true });
    return () => { document.removeEventListener("pointerdown", fora, true); document.removeEventListener("scroll", esconderDica, true); };
  }, []);
  // posição: à direita/abaixo do ponteiro, virando para o outro lado perto das bordas (calculado sem medir o DOM
  // por tamanho máximo conhecido, para não custar um layout por movimento)
  let x = 0, y = 0;
  if (e) {
    const W = 240, H = 110;
    // A-01: ponteiro e janela vêm em px da tela; a conta é toda em px de CSS
    const px = emCss(e.x), py = emCss(e.y);
    x = px + 14 + W > emCss(innerWidth) - 6 ? Math.max(6, px - W - 14) : px + 14;
    y = py + 14 + H > emCss(innerHeight) - 6 ? Math.max(6, py - H - 14) : py + 14;
  }
  return (
    <div className={`pn-dica ${e ? "on" : ""}`} role="status" aria-live="off" style={{ transform: `translate3d(${x}px,${y}px,0)` }}>
      {e?.conteudo}
    </div>
  );
}
