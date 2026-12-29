import { useEffect, useRef, useState } from "react";
import { brl } from "../../lib/format.ts";
import { brlSemCentavos, inteiro, numeroAte, numeroCasas } from "../../lib/numeros.ts";

export type Formato = "brl" | "brl2" | "int" | "pct";

export const fmtPct = (v: number, d = 1) => numeroCasas(v, d) + "%";

export function formatar(v: number, f: Formato = "brl"): string {
  if (f === "brl") return brlSemCentavos(v);
  if (f === "brl2") return brl(v);
  if (f === "pct") return fmtPct(v);
  return inteiro(Math.round(v));
}

/** Valor curto para eixos: 1,2 mil, 3 mi. */
export function curto(v: number): string {
  const a = Math.abs(v);
  if (a >= 1e6) return numeroAte(v / 1e6, 1) + " mi";
  if (a >= 1e3) return numeroAte(v / 1e3, 1) + " mil";
  return String(Math.round(v));
}

/** Maior valor "redondo" que cobre `v` (1, 2, 2,5, 5, 10 × potência de 10). */
export function niceMax(v: number): number {
  if (!(v > 0)) return 1;
  const p = 10 ** Math.floor(Math.log10(v));
  const n = v / p;
  return (n <= 1 ? 1 : n <= 2 ? 2 : n <= 2.5 ? 2.5 : n <= 5 ? 5 : 10) * p;
}

/** Largura útil do elemento (re-mede ao redimensionar). */
export function useLargura<T extends HTMLElement>(minimo = 120) {
  const ref = useRef<T>(null);
  const [w, setW] = useState(0);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const mede = () => setW(Math.max(minimo, Math.floor(el.clientWidth)));
    mede();
    const ro = new ResizeObserver(mede);
    ro.observe(el);
    return () => ro.disconnect();
  }, [minimo]);
  return [ref, w] as const;
}

export const CORES = ["var(--pn-c1)", "var(--pn-c2)", "var(--pn-c3)", "var(--pn-c4)", "var(--pn-outros)"];
export const TONS: Record<string, string> = {
  ok: "var(--success)", perigo: "var(--danger)", aviso: "var(--warning)", info: "var(--info)", outros: "var(--pn-outros)",
};

/** Barra com os cantos de cima arredondados (colunas). */
export function colunaPath(x0: number, x1: number, yTopo: number, yBase: number, r = 4): string {
  const rr = Math.min(r, (x1 - x0) / 2, Math.max(0, yBase - yTopo));
  return `M${x0},${yBase}V${yTopo + rr}Q${x0},${yTopo} ${x0 + rr},${yTopo}H${x1 - rr}Q${x1},${yTopo} ${x1},${yTopo + rr}V${yBase}Z`;
}
