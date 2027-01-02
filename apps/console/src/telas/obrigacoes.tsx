import { CartaoPrazos } from "./prazos";
import "./seguranca.css";

export function ObrigacoesTela() {
  return (
    <section className="scr" aria-labelledby="h-obr">
      <div className="page-head"><div><div className="eyebrow">Prazos do negócio</div><h1 id="h-obr">Agenda de obrigações</h1></div></div>
      <div className="grid"><CartaoPrazos tipo="obrigacao" /></div>
    </section>
  );
}
