import { useRef } from "react";
import { useCrescer } from "../entrada";
import { dicaProps } from "./Dica";
import { colunaPath } from "./util";

type SparkProps = {
  valores: number[];
  w: number;
  h?: number;
  /** «barras» (padrão desde a RV-05): o período atual em destaque e os anteriores claros; «area» e «linha»: a tendência de antes. */
  tipo?: "barras" | "area" | "linha";
  rotulo?: string;
  /** Rótulo de cada ponto e formatação do valor, para a dica das barras. */
  rotulos?: string[];
  fmt?: (v: number) => string;
};

/** Minigráfico de tendência. Decorativo para leitor de tela: o valor vem no texto do cartão. */
export function Spark({ valores, w, h = 34, tipo = "barras", rotulo = "Tendência no período", rotulos, fmt }: SparkProps) {
  const ref = useRef<SVGSVGElement>(null);
  const n = valores.length;
  useCrescer(ref, tipo === "barras" && n > 1 && w > 0);
  if (n < 2) return null;
  if (tipo === "barras") {
    const mx = Math.max(...valores, 0) || 1;
    const st = w / n, gap = st > 8 ? 3 : st > 4 ? 1.5 : 0.5, bw = Math.max(1, st - gap), r = Math.min(4, bw / 2);
    return (
      <svg ref={ref} className="pn-spark barras" viewBox={`0 0 ${w} ${h}`} height={h} role="img" aria-label={rotulo}>
        {valores.map((v, i) => {
          const atual = i === n - 1, alt = Math.max(3, (Math.max(0, v) / mx) * h), x0 = i * st + gap / 2;
          const dica = rotulos?.[i] != null && fmt ? dicaProps(<><span className="t">{rotulos[i]}{atual ? " · atual" : ""}</span><br /><b>{fmt(v)}</b></>) : {};
          return <path key={i} className={atual ? "pn-sb atual" : "pn-sb"} data-cresce="y" d={colunaPath(x0, x0 + bw, h - alt, h, r)} {...dica} />;
        })}
      </svg>
    );
  }
  const mn = Math.min(...valores), mx = Math.max(...valores), rg = mx - mn || 1;
  const px = (i: number) => (i / (n - 1)) * (w - 2) + 1;
  const py = (v: number) => h - 3 - ((v - mn) / rg) * (h - 7);
  const linha = "M" + valores.map((v, i) => `${px(i).toFixed(1)},${py(v).toFixed(1)}`).join("L");
  return (
    <svg ref={ref} className="pn-spark" viewBox={`0 0 ${w} ${h}`} height={h} role="img" aria-label={rotulo}>
      {tipo !== "linha" && <path d={`${linha}L${w - 1},${h}L1,${h}Z`} fill="var(--pn-c1)" fillOpacity=".12" />}
      <path d={linha} fill="none" stroke="var(--pn-c1)" strokeWidth="1.8" strokeLinejoin="round" strokeLinecap="round" />
      <circle cx={px(n - 1)} cy={py(valores[n - 1])} r="3" fill="var(--pn-c1)" stroke="var(--surface)" strokeWidth="2" />
    </svg>
  );
}
