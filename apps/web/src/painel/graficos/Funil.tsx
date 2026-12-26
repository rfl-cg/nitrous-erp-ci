import { fmtPct } from "./util";
import { numeroAte } from "../../lib/numeros";

export type EtapaFunil = { rotulo: string; n: number; cor: string; rota?: string };

/** Funil: cada etapa é uma barra proporcional à primeira; mostra quantos avançam de uma etapa para a seguinte. */
export function Funil({ etapas, onAbrir }: { etapas: EtapaFunil[]; onAbrir?: (rota: string) => void }) {
  const base = Math.max(1, etapas[0]?.n ?? 1);
  return (
    <div className="pn-funil" role="list">
      {etapas.map((e, i) => {
        const pct = (e.n / base) * 100;
        return (
          <div key={i} role="listitem">
            <button type="button" className="pn-step" disabled={!e.rota} onClick={() => e.rota && onAbrir?.(e.rota)}>
              <span className="lbl"><span>{e.rotulo}</span><span className="num">{numeroAte(e.n, 3)}</span></span>
              <span className="barra" style={{ width: `${Math.max(18, pct)}%`, background: e.cor }}><span className="num">{fmtPct(pct, 0)}</span></span>
            </button>
            {i < etapas.length - 1 && <div className="pn-conv">{fmtPct(etapas[i].n > 0 ? (etapas[i + 1].n / etapas[i].n) * 100 : 0, 0)} avançam</div>}
          </div>
        );
      })}
    </div>
  );
}
