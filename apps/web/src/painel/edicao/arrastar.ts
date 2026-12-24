import { reduzMovimento } from "../../lib/midia";
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { emCss } from "../../lib/tamanho-tela";

// Arrastar e soltar próprio, com Pointer Events (mouse e toque). Só se arrasta pelo ícone ⋮⋮ (touch-action: none nele);
// o resto da tela rola normalmente. O «fantasma» segue o ponteiro por `transform`; os vizinhos se animam (FLIP, também
// só `transform`). Sem arrastar, há as setas e o teclado (plano §7).

/** Anima os itens da grade quando mudam de lugar (FLIP). Compara com as posições da última renderização. */
export function useFlip(grade: RefObject<HTMLElement | null>, chave: string) {
  const antes = useRef(new Map<string, { x: number; y: number }>());
  useLayoutEffect(() => {
    const g = grade.current;
    if (!g) return;
    const gr = g.getBoundingClientRect();
    const agora = new Map<string, { x: number; y: number }>();
    g.querySelectorAll<HTMLElement>("[data-uid]").forEach((el) => {
      const r = el.getBoundingClientRect();
      const p = { x: r.left - gr.left, y: r.top - gr.top };
      agora.set(el.dataset.uid!, p);
      const o = antes.current.get(el.dataset.uid!);
      if (!o || reduzMovimento()) return;
      const dx = o.x - p.x, dy = o.y - p.y;
      if (Math.abs(dx) < 1 && Math.abs(dy) < 1) return;
      el.animate([{ transform: `translate(${emCss(dx)}px,${emCss(dy)}px)` }, { transform: "none" }], { duration: 200, easing: "cubic-bezier(.2,.8,.2,1)" });
    });
    antes.current = agora;
  }, [grade, chave]);
}

export type Fantasma = { uid: string; w: number; h: number; titulo: string };

type Opcoes = {
  grade: RefObject<HTMLElement | null>;
  ativo: boolean;
  titulo: (uid: string) => string;
  /** Posiciona `uid` antes de `antes` (nulo = fim). */
  aoMover: (uid: string, antes: string | null) => void;
  aoTerminar: () => void;
};

export function useArrastar({ grade, ativo, titulo, aoMover, aoTerminar }: Opcoes) {
  const [fantasma, setFantasma] = useState<Fantasma | null>(null);
  const el = useRef<HTMLDivElement | null>(null);
  const arrasto = useRef<{ uid: string; id: number; dx: number; dy: number; y: number } | null>(null);
  const cb = useRef({ aoMover, aoTerminar });
  cb.current = { aoMover, aoTerminar };

  const mover = (x: number, y: number) => {
    const a = arrasto.current;
    if (a && el.current) el.current.style.transform = `translate3d(${emCss(x - a.dx)}px,${emCss(y - a.dy)}px,0)`;
  };

  const iniciar = useCallback((e: React.PointerEvent, uid: string) => {
    const g = grade.current;
    if (!ativo || !g || e.button > 0) return;
    const w = (e.currentTarget as HTMLElement).closest<HTMLElement>("[data-uid]");
    if (!w) return;
    e.preventDefault();
    const r = w.getBoundingClientRect();
    g.setPointerCapture(e.pointerId); // a grade não sai do DOM; o ícone pode mudar de lugar durante o arrasto
    arrasto.current = { uid, id: e.pointerId, dx: e.clientX - r.left, dy: e.clientY - r.top, y: e.clientY };
    setFantasma({ uid, w: emCss(r.width), h: emCss(Math.min(r.height, 140)), titulo: titulo(uid) });
    requestAnimationFrame(() => mover(e.clientX, e.clientY));
  }, [grade, ativo, titulo]);

  useEffect(() => {
    const g = grade.current;
    if (!g || !ativo) return;
    const mexeu = (e: PointerEvent) => {
      const a = arrasto.current;
      if (!a || e.pointerId !== a.id) return;
      a.y = e.clientY;
      mover(e.clientX, e.clientY);
      const alvo = document.elementFromPoint(e.clientX, e.clientY)?.closest<HTMLElement>("[data-uid]");
      if (!alvo || alvo.dataset.uid === a.uid || !g.contains(alvo)) return;
      const r = alvo.getBoundingClientRect(), gr = g.getBoundingClientRect();
      const larga = r.width > gr.width * 0.8;
      const antes = larga ? e.clientY < r.top + r.height / 2 : e.clientX < r.left + r.width / 2;
      const ref = antes ? alvo : (alvo.nextElementSibling as HTMLElement | null);
      cb.current.aoMover(a.uid, ref?.dataset.uid ?? null);
    };
    const fim = (e: PointerEvent) => {
      const a = arrasto.current;
      if (!a || e.pointerId !== a.id) return;
      arrasto.current = null;
      setFantasma(null);
      try { g.releasePointerCapture(e.pointerId); } catch { /* melhor-esforço: já solto */ }
      cb.current.aoTerminar();
    };
    g.addEventListener("pointermove", mexeu);
    g.addEventListener("pointerup", fim);
    g.addEventListener("pointercancel", fim);
    return () => { g.removeEventListener("pointermove", mexeu); g.removeEventListener("pointerup", fim); g.removeEventListener("pointercancel", fim); };
  }, [grade, ativo]);

  // rolagem automática perto das bordas enquanto arrasta
  useEffect(() => {
    if (!fantasma) return;
    let raf = 0;
    const laco = () => {
      const a = arrasto.current;
      if (a) {
        const m = 70, topo = 110;
        if (a.y < m + topo) scrollBy(0, -(m + topo - a.y) / 5);
        else if (a.y > innerHeight - m) scrollBy(0, (a.y - (innerHeight - m)) / 5);
      }
      raf = requestAnimationFrame(laco);
    };
    raf = requestAnimationFrame(laco);
    return () => cancelAnimationFrame(raf);
  }, [fantasma]);

  return { iniciar, fantasma, fantasmaRef: el, arrastando: fantasma?.uid ?? null };
}
