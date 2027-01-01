import { FotoProduto } from "../../ui/FotoProduto";
import { useCrescer } from "../entrada";
import { dicaProps } from "./Dica";
import { TabelaAlt } from "./TabelaAlt";
import { colunaPath, curto, niceMax, useLargura } from "./util";

export type LinhaBarra = { nome: string; valorFmt: string; valor: number; sub?: string; rota?: string; cor?: "c1" | "c2" | "c4"; foto?: string | null };

/** Barras horizontais com nome, valor e (opcional) variação; cada linha é um botão de drill-down. */
export function BarrasH({ linhas, onAbrir, desligado }: { linhas: LinhaBarra[]; onAbrir?: (rota: string) => void; desligado?: boolean }) {
  const mx = Math.max(...linhas.map((l) => l.valor), 1);
  return (
    <div className="pn-rows">
      {linhas.map((l, i) => (
        <button key={i} type="button" className={l.foto === undefined ? "pn-row" : "pn-row pn-row-foto"} disabled={desligado || !l.rota} onClick={() => l.rota && onAbrir?.(l.rota)}
          {...dicaProps(<><b>{l.nome}</b><br />{l.valorFmt}{l.sub && <><br />{l.sub}</>}</>)}>
          {l.foto !== undefined && <FotoProduto id={l.foto} w={96} className="cp-foto-mini" />}
          <span className="nm"><span className="rk">{i + 1}</span><span className="tx">{l.nome}</span></span>
          <span className="vl num">{l.valorFmt}{l.sub && <small>{l.sub}</small>}</span>
          <span className="pn-bar-t"><i className={l.cor ?? ""} data-cresce="x" style={{ transform: `scaleX(${Math.max(0.01, l.valor / mx)})` }} /></span>
        </button>
      ))}
    </div>
  );
}

/** Colunas verticais (ex.: dia da semana); a maior em destaque. */
export function Colunas({ itens, tipo = "barras", nome, valorFmt, tituloCol }: { itens: { rotulo: string; valor: number }[]; tipo?: "barras" | "tabela"; nome: string; valorFmt: (v: number) => string; tituloCol?: string }) {
  const [ref, w] = useLargura<HTMLDivElement>();
  useCrescer(ref, tipo !== "tabela" && w > 0);
  if (tipo === "tabela") return <TabelaAlt colunas={[tituloCol ?? "Dia", nome]} linhas={itens.map((i) => [i.rotulo, valorFmt(i.valor)])} />;
  const h = 190, ml = 36, st = (w - ml - 4) / Math.max(1, itens.length), bw = Math.max(4, Math.min(34, st - 8));
  const mx = Math.max(...itens.map((i) => i.valor), 0);
  const topo = niceMax(mx);
  const yBase = h - 24, area = h - 34;
  return (
    <>
      <div className="pn-chart" ref={ref}>
        {w > 0 && (
          <svg viewBox={`0 0 ${w} ${h}`} height={h} role="img" aria-label={`Gráfico de ${nome}. A tabela alternativa tem os mesmos valores.`}>
            {[0, 1, 2, 3].map((k) => {
              const yy = 10 + area * (1 - k / 3);
              return (
                <g key={k}>
                  <line className="pn-grade" x1={ml} x2={w} y1={yy} y2={yy} />
                  <text className="pn-eixo" x={ml - 6} y={yy + 4} textAnchor="end">{curto((topo * k) / 3)}</text>
                </g>
              );
            })}
            {itens.map((it, i) => {
              const x0 = ml + st * i + st / 2 - bw / 2, y0 = yBase - (it.valor / topo) * area;
              return (
                <g key={i}>
                  <path d={colunaPath(x0, x0 + bw, y0, yBase)} data-cresce="y" fill={it.valor === mx && mx > 0 ? "var(--pn-c2)" : "var(--pn-c1)"} />
                  <text className="pn-eixo" x={x0 + bw / 2} y={h - 8} textAnchor="middle">{it.rotulo}</text>
                  <rect className="pn-hit" x={ml + st * i} y={0} width={st} height={h - 20} {...dicaProps(<><b>{it.rotulo}</b><br />{valorFmt(it.valor)}</>)} />
                </g>
              );
            })}
          </svg>
        )}
      </div>
      {mx > 0 && <div className="pn-sub">Melhor dia: <b>{itens.find((i) => i.valor === mx)?.rotulo}</b></div>}
    </>
  );
}
