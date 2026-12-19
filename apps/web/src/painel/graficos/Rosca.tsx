import { dicaProps } from "./Dica";
import { CORES, TONS, fmtPct } from "./util";

export type FatiaRosca = { rotulo: string; valor: number; valorFmt: string; tom?: string | null; rota?: string };

export const corFatia = (f: FatiaRosca, i: number) => (f.tom ? (TONS[f.tom] ?? CORES[i % 4]) : CORES[Math.min(i, 4)]);

/** Rosca com total no centro e legenda clicável ao lado (a legenda também é a leitura para leitor de tela). */
export function Rosca({ fatias, total, centro, centroSub, onAbrir }: { fatias: FatiaRosca[]; total: number; centro: string; centroSub: string; onAbrir?: (rota: string) => void }) {
  const r = 52, c = 2 * Math.PI * r;
  let off = 0;
  const pct = (v: number) => fmtPct(total > 0 ? (v / total) * 100 : 0, 0);
  return (
    <div className="pn-rosca">
      <div className="pn-chart pn-rosca-g">
        <svg viewBox="0 0 140 140" height="140" role="img" aria-label={`Distribuição: ${fatias.map((f) => `${f.rotulo} ${pct(f.valor)}`).join(", ")}`}>
          {fatias.map((f, i) => {
            const len = total > 0 ? (f.valor / total) * c : 0, gap = fatias.length > 1 ? 2 : 0, seg = Math.max(0, len - gap);
            const el = (
              <circle key={i} cx="70" cy="70" r={r} fill="none" stroke={corFatia(f, i)} strokeWidth="16" strokeDasharray={`${seg} ${c - seg}`} strokeDashoffset={-off} transform="rotate(-90 70 70)" style={{ pointerEvents: "stroke" }}
                {...dicaProps(<><span className="sw" style={{ background: corFatia(f, i) }} />{f.rotulo}: <b>{f.valorFmt}</b> ({pct(f.valor)})</>)} />
            );
            off += len;
            return el;
          })}
          <text x="70" y="68" textAnchor="middle" fontSize="17" fontWeight="600" fill="var(--text)">{centro}</text>
          <text x="70" y="86" textAnchor="middle" className="pn-eixo">{centroSub}</text>
        </svg>
      </div>
      <div className="pn-rows">
        {fatias.map((f, i) => (
          <button key={i} type="button" className="pn-row curta" disabled={!f.rota} onClick={() => f.rota && onAbrir?.(f.rota)}>
            <span className="nm"><i className="pn-dot" style={{ background: corFatia(f, i) }} /><span className="tx">{f.rotulo}</span></span>
            <span className="vl num">{pct(f.valor)}</span>
          </button>
        ))}
      </div>
    </div>
  );
}
