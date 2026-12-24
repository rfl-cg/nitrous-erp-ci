// VU-13: depois do check-out, o resumo da visita e a próxima parada (prévia aprovada `crm-campo-preview.html`, «Visita concluída»).
// Tudo sai do que já está no aparelho: vale sem sinal.
import { Check, NavigationArrow } from "@phosphor-icons/react";
import { fmtDiaSemanaMes } from "../../lib/datas";
import { Sheet } from "../../ui/ui";
import type { ResumoVisita } from "./Checkout";
import { linkNavegar, type DiaVisto } from "./rota-local";
import "./crm-campo.css";
import "./rota.css";

export function VisitaConcluidaSheet({ resumo, dia, onFechar }: { resumo: ResumoVisita | null; dia: DiaVisto | undefined; onFechar: () => void }) {
  if (!resumo) return <Sheet open={false} onClose={onFechar} title="Visita concluída">{null}</Sheet>;
  const paradas = dia?.paradas ?? [];
  const outras = paradas.filter((p) => p.cliente_id !== resumo.cliente_id);
  const feitaJa = (p: (typeof paradas)[number]) => !!p.visita_id && !p.em_andamento;
  const prospects = dia?.prospeccoes ?? [];
  const total = paradas.length + prospects.length;
  const feitas = outras.filter(feitaJa).length + (outras.length < paradas.length ? 1 : 0) + prospects.filter((p) => p.visitada).length;
  const proxima = outras.find((p) => !feitaJa(p));
  const ir = proxima && proxima.lat != null && proxima.lng != null ? linkNavegar({ lat: proxima.lat, lng: proxima.lng, nome: proxima.nome }) : null;
  const resultado = resumo.resultado === "pedido" ? "Vendeu" : `Não vendeu · ${resumo.motivos}`;

  return (
    <Sheet
      open
      onClose={onFechar}
      title="Visita concluída"
      footer={
        <div className="rt-fim-acoes">
          {ir && <a className="btn primary" href={ir} onClick={onFechar} data-testid="visita-concluida-ir"><NavigationArrow className="ic" />Ir para {proxima!.nome}</a>}
          <button type="button" className={`btn ${ir ? "" : "primary"}`} onClick={onFechar} data-testid="visita-concluida-voltar">Voltar à rota</button>
        </div>
      }
    >
      <div className="rt-fim" data-testid="visita-concluida">
        <span className="rt-fim-ok" aria-hidden="true"><Check className="ic" weight="bold" /></span>
        <b className="rt-fim-nome">{resumo.nome}</b>
        <small role="status">Check-out feito{resumo.minutos > 0 ? ` · ${resumo.minutos} min` : ""}</small>
        <dl className="rt-fim-lista">
          <div><dt>Resultado</dt><dd>{resultado}</dd></div>
          {resumo.proxima && <div><dt>Próxima visita</dt><dd className="num">{fmtDiaSemanaMes(`${resumo.proxima}T12:00:00`, "short").replace(".,", ",")}</dd></div>}
          {total > 0 && <div><dt>Visitas de hoje</dt><dd className="num">{feitas} de {total}</dd></div>}
          {proxima && !ir && <div><dt>Próxima parada</dt><dd>{proxima.nome}</dd></div>}
        </dl>
      </div>
    </Sheet>
  );
}
