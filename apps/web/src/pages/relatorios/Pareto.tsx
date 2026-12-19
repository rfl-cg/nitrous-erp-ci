import type { Schemas } from "@nitrous/api-client";
import { brl } from "../../lib/format";
import { compacto } from "../../lib/numeros";

type Grafico = Schemas["RelatorioGrafico"];

const curto = (s: string) => (s.length > 14 ? `${s.slice(0, 13)}…` : s);

/** Gráfico de Pareto da Curva ABC: barras com o valor de cada item (A escuro, B e C mais claros) e a linha da porcentagem acumulada. */
export function Pareto({ g }: { g: Grafico }) {
  const W = 480;
  const H = 320;
  const pl = 48;
  const pr = 40;
  const pt = 14;
  const pb = 86;
  const pts = g.pontos;
  const max = Math.max(1, ...pts.map((p) => Number(p.valor)));
  const larg = (W - pl - pr) / Math.max(1, pts.length);
  const bw = Math.min(34, larg * 0.62);
  const cx = (i: number) => pl + larg * i + larg / 2;
  const yv = (v: number) => pt + (H - pt - pb) * (1 - v / max);
  const yp = (p: number) => pt + (H - pt - pb) * (1 - p / 100);
  const linha = pts.map((p, i) => `${i === 0 ? "M" : "L"}${cx(i).toFixed(1)} ${yp(Number(p.acumulado)).toFixed(1)}`).join(" ");
  return (
    <div className="rel-pareto" data-testid="rel-grafico">
      <h2>{g.titulo}</h2>
      <p>{g.subtitulo}</p>
      <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label={g.titulo}>
        {[0, 25, 50, 75, 100].map((p) => (
          <g key={p}>
            <line className="grid" x1={pl} x2={W - pr} y1={yp(p)} y2={yp(p)} />
            <text x={pl - 6} y={yp(p) + 3} textAnchor="end">
              {compacto((max * p) / 100)}
            </text>
            <text x={W - pr + 6} y={yp(p) + 3}>
              {p}%
            </text>
          </g>
        ))}
        {pts.map((p, i) => (
          <g key={`${p.rotulo}-${i}`}>
            <rect className={`barra c-${p.classe}`} x={cx(i) - bw / 2} y={yv(Number(p.valor))} width={bw} height={Math.max(0, yv(0) - yv(Number(p.valor)))} rx="3" data-testid="rel-barra">
              <title>{`${p.rotulo}: ${brl(p.valor)} · ${p.acumulado}% acumulado · classe ${p.classe}`}</title>
            </rect>
            <text transform={`translate(${cx(i)} ${H - pb + 12}) rotate(-45)`} textAnchor="end">
              {curto(p.rotulo)}
            </text>
          </g>
        ))}
        {pts.length > 0 && <path className="acum" d={linha} />}
        {pts.map((p, i) => (
          <circle key={i} className="ponto" cx={cx(i)} cy={yp(Number(p.acumulado))} r="3" />
        ))}
      </svg>
      <div className="leg">
        <span>
          <i className="c-A" /> Valor total
        </span>
        <span>
          <i className="linha" /> Percentual acumulado
        </span>
      </div>
    </div>
  );
}
