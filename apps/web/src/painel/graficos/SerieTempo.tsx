import { useState } from "react";
import { useCrescer } from "../entrada";
import { dicaProps } from "./Dica";
import { TabelaAlt } from "./TabelaAlt";
import { curto, formatar, niceMax, useLargura, type Formato } from "./util";

export type SerieProps = {
  rotulos: string[];
  dicas: string[];
  atual: number[];
  anterior?: number[] | null;
  tipo?: "area" | "linha" | "barras" | "tabela";
  formato?: Formato;
  nome: string;
  altura?: number;
  nomeAnterior?: string;
};

/** Evolução no tempo: área, linha ou barras, com a série de comparação tracejada ao fundo e tabela como alternativa. */
export function SerieTempo({ rotulos, dicas, atual, anterior, tipo = "area", formato = "brl", nome, altura = 190, nomeAnterior = "Período anterior" }: SerieProps) {
  const [ref, w] = useLargura<HTMLDivElement>();
  const [ativo, setAtivo] = useState<number | null>(null);
  useCrescer(ref, tipo === "barras" && w > 0);
  const fmt = (v: number) => formatar(v, formato);
  if (tipo === "tabela") {
    return <TabelaAlt colunas={["Data", nome, ...(anterior ? [nomeAnterior] : [])]} linhas={dicas.map((d, i) => [d, fmt(atual[i]), ...(anterior ? [fmt(anterior[i] ?? 0)] : [])])} />;
  }
  const n = atual.length;
  const m = { l: 44, r: 8, t: 8, b: 22 };
  const iw = w - m.l - m.r, ih = altura - m.t - m.b;
  const mx = niceMax(Math.max(0, ...atual, ...(anterior ?? [0])) * 1.04);
  const y = (v: number) => m.t + ih - (v / mx) * ih;
  const step = iw / Math.max(1, n);
  const x = (i: number) => m.l + step * (i + 0.5);
  const cada = Math.max(1, Math.ceil(n / Math.max(2, Math.floor(iw / 58))));
  const caminho = (a: number[]) => "M" + a.map((v, i) => `${x(i).toFixed(1)},${y(v).toFixed(1)}`).join("L");
  const bw = Math.max(3, Math.min(28, step - 3));
  return (
    <>
      <div className="pn-legenda">
        <span><i style={{ background: "var(--pn-c1)" }} />{nome}</span>
        {anterior && <span><i className="trac" />{nomeAnterior}</span>}
      </div>
      <div className="pn-chart" ref={ref}>
        {w > 0 && n > 0 && (
          <svg viewBox={`0 0 ${w} ${altura}`} height={altura} role="img" aria-label={`Gráfico de ${nome}. A tabela alternativa tem os mesmos valores.`} onPointerLeave={() => setAtivo(null)}>
            {[0, 1, 2, 3, 4].map((k) => {
              const v = (mx * k) / 4, yy = y(v);
              return (
                <g key={k}>
                  <line className="pn-grade" x1={m.l} x2={w - m.r} y1={yy} y2={yy} />
                  <text className="pn-eixo" x={m.l - 8} y={yy + 4} textAnchor="end">{curto(v)}</text>
                </g>
              );
            })}
            {rotulos.map((r, i) => i % cada === 0 && <text key={i} className="pn-eixo" x={x(i)} y={altura - 6} textAnchor="middle">{r}</text>)}
            {tipo === "barras" ? (
              <>
                {atual.map((v, i) => {
                  const x0 = x(i) - bw / 2, r = Math.min(4, bw / 2);
                  return <path key={i} d={`M${x0},${m.t + ih}V${y(v) + r}Q${x0},${y(v)} ${x0 + r},${y(v)}H${x0 + bw - r}Q${x0 + bw},${y(v)} ${x0 + bw},${y(v) + r}V${m.t + ih}Z`} fill="var(--pn-c1)" data-cresce="y" opacity={ativo === null || ativo === i ? 1 : 0.55} />;
                })}
                {anterior && <path d={caminho(anterior)} fill="none" stroke="var(--text-3)" strokeWidth="1.5" strokeDasharray="4 3" />}
              </>
            ) : (
              <>
                {tipo !== "linha" && <path d={`${caminho(atual)}L${x(n - 1)},${m.t + ih}L${x(0)},${m.t + ih}Z`} fill="var(--pn-c1)" fillOpacity=".12" />}
                {anterior && <path d={caminho(anterior)} fill="none" stroke="var(--text-3)" strokeWidth="1.5" strokeDasharray="4 3" />}
                <path d={caminho(atual)} fill="none" stroke="var(--pn-c1)" strokeWidth="2" strokeLinejoin="round" strokeLinecap="round" />
                {n <= 31 && atual.map((v, i) => <circle key={i} cx={x(i)} cy={y(v)} r="2.5" fill="var(--pn-c1)" stroke="var(--surface)" strokeWidth="1.5" />)}
              </>
            )}
            {ativo !== null && <line className="pn-cursor" x1={x(ativo)} x2={x(ativo)} y1={m.t} y2={m.t + ih} />}
            {atual.map((v, i) => {
              const dp = dicaProps(
                  <>
                    <span className="t">{dicas[i]}</span><br />
                    <span className="sw" style={{ background: "var(--pn-c1)" }} />{nome}: <b>{fmt(v)}</b>
                    {anterior && <><br /><span className="sw" style={{ background: "var(--text-3)" }} />{nomeAnterior}: <b>{fmt(anterior[i] ?? 0)}</b></>}
                  </>,
                );
              return <rect key={i} className="pn-hit" x={x(i) - step / 2} y={m.t} width={step} height={ih} {...dp} onPointerEnter={() => setAtivo(i)} onPointerDown={(e) => { dp.onPointerDown(e); setAtivo(i); }} />;
            })}
          </svg>
        )}
      </div>
    </>
  );
}
