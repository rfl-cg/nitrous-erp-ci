import { type Schemas } from "@nitrous/api-client";
import { CheckCircle } from "@phosphor-icons/react";
import { type ReactNode } from "react";

type Itens = Schemas["ExecucaoGC"]["progresso"];

/** Uma barra por recurso: serve à migração, à leitura da prévia e ao desfazimento. */
export function Progresso({ itens, detalhe }: { itens: Itens; detalhe: (p: Itens[number]) => ReactNode }) {
  return (
    <ul className="gc-progresso">
      {itens.map((p) => {
        const frac = p.status === "concluido" ? 1 : p.total > 0 ? Math.min(p.lidos / p.total, 1) : 0;
        return (
          <li key={p.recurso}>
            <div className="gc-progresso-cab">
              <span>
                {p.status === "concluido" && <CheckCircle className="ic sm" weight="fill" aria-hidden="true" />} {p.titulo}
              </span>
              <small className="muted">{detalhe(p)}</small>
            </div>
            <div className="gc-barra" role="progressbar" aria-label={p.titulo} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(frac * 100) /* guarda-arred: barra de progresso em % */}>
              <span style={{ transform: `scaleX(${frac})` }} />
            </div>
          </li>
        );
      })}
    </ul>
  );
}
