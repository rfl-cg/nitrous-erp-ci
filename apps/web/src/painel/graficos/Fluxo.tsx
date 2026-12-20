import { useCrescer } from "../entrada";
import { dicaProps } from "./Dica";
import { TabelaAlt } from "./TabelaAlt";
import { colunaPath, curto, formatar, niceMax, useLargura } from "./util";

export type FluxoProps = { rotulos: string[]; dicas: string[]; entradas: number[]; saidas: number[]; saldo: number[]; horizonte: number; tipo?: "barras" | "tabela" };

/** Fluxo projetado: entradas e saídas em colunas e, logo abaixo, o saldo em linha, com o mesmo eixo de datas (um eixo vertical por gráfico). */
export function Fluxo({ rotulos, dicas, entradas, saidas, saldo, horizonte, tipo = "barras" }: FluxoProps) {
  const [ref, w] = useLargura<HTMLDivElement>();
  const n = entradas.length;
  useCrescer(ref, tipo !== "tabela" && w > 0);
  if (tipo === "tabela") {
    return <TabelaAlt colunas={["Data", "Entradas", "Saídas", "Saldo projetado"]} linhas={dicas.map((d, i) => [d, formatar(entradas[i]), formatar(saidas[i]), formatar(saldo[i])])} />;
  }
  const hT = 120, hB = 86, gap = 22, h = hT + hB + gap + 30, ml = 44, iw = w - ml - 8;
  const st = iw / Math.max(1, n), bw = Math.max(3, Math.min(22, st / 2 - 1.5));
  const mxB = niceMax(Math.max(0, ...entradas, ...saidas));
  const mnS = Math.min(...saldo) * 0.96, mxS = Math.max(...saldo) * 1.02;
  const yb = (v: number) => 8 + hT - (v / mxB) * hT;
  const ys = (v: number) => 8 + hT + gap + hB - ((v - mnS) / (mxS - mnS || 1)) * hB;
  const cada = Math.max(1, Math.ceil(n / Math.max(2, Math.floor(iw / 58))));
  const cx = (i: number) => ml + st * (i + 0.5);
  const grade = (v: number, key: string) => {
    const yy = key.startsWith("b") ? yb(v) : ys(v);
    return (
      <g key={key}>
        <line className="pn-grade" x1={ml} x2={w - 8} y1={yy} y2={yy} />
        <text className="pn-eixo" x={ml - 8} y={yy + 4} textAnchor="end">{curto(v)}</text>
      </g>
    );
  };
  return (
    <>
      <div className="pn-legenda">
        <span><i style={{ background: "var(--pn-c1)" }} />Entradas previstas</span>
        <span><i style={{ background: "var(--pn-c2)" }} />Saídas previstas</span>
        <span><i className="linha" />Saldo projetado (escala própria, abaixo)</span>
      </div>
      <div className="pn-chart" ref={ref}>
        {w > 0 && n > 0 && (
          <svg viewBox={`0 0 ${w} ${h}`} height={h} role="img" aria-label={`Fluxo de caixa projetado para ${horizonte} dias. A tabela alternativa tem os mesmos valores.`}>
            {[0, 1, 2].map((k) => grade((mxB * k) / 2, `b${k}`))}
            {[0, 1].map((k) => grade(mnS + (mxS - mnS) * k, `s${k}`))}
            {rotulos.map((r, i) => i % cada === 0 && <text key={i} className="pn-eixo" x={cx(i)} y={h - 4} textAnchor="middle">{r}</text>)}
            {entradas.map((e, i) => (
              <g key={i}>
                <path d={colunaPath(cx(i) - bw - 1, cx(i) - 1, yb(e), 8 + hT, 3)} data-cresce="y" fill="var(--pn-c1)" />
                <path d={colunaPath(cx(i) + 1, cx(i) + bw, yb(saidas[i]), 8 + hT, 3)} data-cresce="y" fill="var(--pn-c2)" />
              </g>
            ))}
            <path d={"M" + saldo.map((v, i) => `${cx(i).toFixed(1)},${ys(v).toFixed(1)}`).join("L")} fill="none" stroke="var(--text)" strokeWidth="2" strokeLinejoin="round" />
            {entradas.map((e, i) => (
              <rect key={i} className="pn-hit" x={ml + st * i} y={0} width={st} height={h - 14}
                {...dicaProps(
                  <>
                    <span className="t">{dicas[i]}</span><br />
                    <span className="sw" style={{ background: "var(--pn-c1)" }} />Entradas: <b>{formatar(e)}</b><br />
                    <span className="sw" style={{ background: "var(--pn-c2)" }} />Saídas: <b>{formatar(saidas[i])}</b><br />
                    Saldo projetado: <b>{formatar(saldo[i])}</b>
                  </>,
                )} />
            ))}
          </svg>
        )}
      </div>
    </>
  );
}
