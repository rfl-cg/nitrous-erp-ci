// Arrastar cartões entre colunas com eventos de ponteiro (sem biblioteca), compartilhado pelos quadros (YT-06 Vendas/Orçamentos e LX-07b Entregas).
// Só anima transform e opacity. No toque, segura 260 ms para começar (antes disso o dedo rola a página).
import { useLayoutEffect, useRef, useState } from "react";
import { emCss } from "../../lib/tamanho-tela";

type Opcoes<T> = {
  /** Texto de por que o cartão não pode ser arrastado ("" = pode). */
  travado: (item: T) => string;
  /** Coluna em que o cartão está agora. */
  colunaDe: (item: T) => string;
  /** Soltou em outra coluna. */
  aoSoltar: (item: T, coluna: string) => void;
};

export function useArrastar<T>({ travado, colunaDe, aoSoltar }: Opcoes<T>) {
  const [arr, setArr] = useState<{ item: T; w: number } | null>(null);
  const [alvo, setAlvo] = useState("");
  const voo = useRef<HTMLDivElement>(null);
  const trilha = useRef<HTMLDivElement>(null);
  const pos = useRef({ x: 0, y: 0, ox: 0, oy: 0 });
  const soltou = useRef(false);
  useLayoutEffect(() => {
    if (arr && voo.current) voo.current.style.transform = `translate3d(${emCss(pos.current.x - pos.current.ox)}px, ${emCss(pos.current.y - pos.current.oy)}px, 0) rotate(-1.5deg) scale(1.02)`;
  }, [arr]);

  const aoPressionar = (e: React.PointerEvent<HTMLElement>, item: T) => {
    if (e.button !== 0 || travado(item) || (e.target as HTMLElement).closest("button,a,input,select")) return;
    const rect = e.currentTarget.getBoundingClientRect();
    const toque = e.pointerType === "touch";
    const x0 = e.clientX, y0 = e.clientY;
    let ativo = false;
    let timer = 0;
    let colAtual = "";
    const iniciar = () => {
      ativo = true;
      pos.current = { x: x0, y: y0, ox: x0 - rect.left, oy: y0 - rect.top };
      setArr({ item, w: emCss(rect.width) });
    };
    const fim = () => {
      clearTimeout(timer);
      document.removeEventListener("pointermove", aoMover);
      document.removeEventListener("pointerup", soltar);
      document.removeEventListener("pointercancel", cancelar);
      document.removeEventListener("keydown", tecla);
      document.removeEventListener("touchmove", travar);
      setArr(null);
      setAlvo("");
    };
    const travar = (ev: TouchEvent) => ativo && ev.cancelable && ev.preventDefault();
    const aoMover = (ev: PointerEvent) => {
      const d = Math.hypot(ev.clientX - x0, ev.clientY - y0);
      if (!ativo) {
        if (toque && d > 8) return fim(); // o dedo foi rolar a página, não segurar
        if (!toque && d > 4) iniciar();
        else return;
      }
      pos.current.x = ev.clientX;
      pos.current.y = ev.clientY;
      if (voo.current) voo.current.style.transform = `translate3d(${emCss(ev.clientX - pos.current.ox)}px, ${emCss(ev.clientY - pos.current.oy)}px, 0) rotate(-1.5deg) scale(1.02)`;
      const col = (document.elementFromPoint(ev.clientX, ev.clientY) as HTMLElement | null)?.closest<HTMLElement>("[data-col]")?.dataset.col ?? "";
      if (col !== colAtual) { colAtual = col; setAlvo(col); }
      const b = trilha.current;
      if (b) {
        const br = b.getBoundingClientRect();
        if (ev.clientX < br.left + 48) b.scrollLeft -= 14;
        else if (ev.clientX > br.right - 48) b.scrollLeft += 14;
      }
    };
    const soltar = () => {
      const quis = ativo;
      const para = colAtual;
      if (quis) { soltou.current = true; setTimeout(() => (soltou.current = false), 60); }
      fim();
      if (quis && para && para !== colunaDe(item)) aoSoltar(item, para);
    };
    const cancelar = () => fim();
    const tecla = (ev: KeyboardEvent) => ev.key === "Escape" && fim();
    document.addEventListener("pointermove", aoMover);
    document.addEventListener("pointerup", soltar);
    document.addEventListener("pointercancel", cancelar);
    document.addEventListener("keydown", tecla);
    document.addEventListener("touchmove", travar, { passive: false });
    if (toque) timer = window.setTimeout(iniciar, 260);
  };
  return { arr, alvo, voo, trilha, soltou, aoPressionar };
}
