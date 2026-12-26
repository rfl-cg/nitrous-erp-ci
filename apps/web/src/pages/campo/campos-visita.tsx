// Os campos da visita que o check-in («Sem pedido») e o check-out têm em comum: o motivo (VU-03, um ou mais, nada marcado de saída)
// e a próxima visita com um toque (VU-14). O campo de data continua existindo (preenchido pela fala ou por «Outra data»).
import { useState, type ReactNode } from "react";
import { fmtDiaSemanaMes, hojeISO, somaDias } from "../../lib/datas";
import { MOTIVOS_SEM_PEDIDO } from "./rota-local";
import "./rota.css";
import "./crm-campo.css";

export function Motivos({ marcados, onMudar }: { marcados: string[]; onMudar: (m: string[]) => void }) {
  return (
    <>
      <div className="cp-lab"><span>Motivo (um ou mais)</span><span className="crm-obrig">obrigatório</span></div>
      <div className="rt-motivos" role="group" aria-label="Motivo">
        {MOTIVOS_SEM_PEDIDO.map((m) => (
          <button type="button" key={m} aria-pressed={marcados.includes(m)} onClick={() => onMudar(marcados.includes(m) ? marcados.filter((x) => x !== m) : [...marcados, m])}>{m}</button>
        ))}
      </div>
    </>
  );
}

const PRAZOS = [7, 14, 30] as const;
/** «qui 31/12» */
const diaCurto = (iso: string) => fmtDiaSemanaMes(`${iso}T12:00:00`, "short").replace(".,", "").replace(",", "");

/** `sugerida`: a data que vale se nada for escolhido (pela frequência do cliente); o botão dela já aparece marcado. */
export function ProximaVisita({ id, testid, valor, sugerida, onMudar, children }: { id: string; testid: string; valor: string; sugerida?: string; onMudar: (v: string) => void; children?: ReactNode }) {
  const [outra, setOutra] = useState(false);
  const hoje = hojeISO();
  const prazos = PRAZOS.map((n) => ({ n, data: somaDias(hoje, n) }));
  const vale = valor || sugerida || "";
  const comData = outra || (!!vale && !prazos.some((p) => p.data === vale));
  return (
    <div className="rt-campo">
      <span className="rt-lb" id={`${id}-rotulo`}>Próxima visita</span>
      <div className="rt-motivos" role="group" aria-labelledby={`${id}-rotulo`} data-testid={`${testid}-prazos`}>
        {prazos.map((p) => (
          <button type="button" key={p.n} className="num" aria-pressed={!outra && vale === p.data} onClick={() => { setOutra(false); onMudar(valor === p.data ? "" : p.data); }} data-dias={p.n}>
            {p.n === 7 ? "Em 7 dias" : `Em ${p.n}`} · {diaCurto(p.data)}
          </button>
        ))}
        <button type="button" aria-pressed={comData} aria-expanded={comData} aria-controls={id} onClick={() => setOutra((v) => !v)} data-testid={`${testid}-outra`}>Outra data</button>
      </div>
      <input id={id} className="in" type="date" aria-labelledby={`${id}-rotulo`} min={somaDias(hoje, 1)} value={valor} hidden={!comData} onChange={(e) => onMudar(e.target.value)} data-testid={testid} />
      {children}
    </div>
  );
}
