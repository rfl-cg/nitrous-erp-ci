import { useState } from "react";
import { get } from "../api";
import { data, num, pct } from "../format";
import type { FunilCadastro } from "../tipos";
import { Barra, Card, Estado, Kpi, useCarga } from "../ui";

export function FunilTela() {
  const [dias, setDias] = useState(30);
  const c = useCarga(() => get<FunilCadastro>(`/plataforma/funil?dias=${dias}`), [dias], 300_000);
  return (
    <section className="scr" aria-labelledby="h-funil">
      <div className="page-head">
        <div><div className="eyebrow">Pontos de desistência das empresas</div><h1 id="h-funil">Funil de cadastro</h1></div>
        <div className="actions">
          <div className="seg" role="group" aria-label="Período">
            {[7, 30, 90].map((d) => <button key={d} aria-pressed={dias === d} onClick={() => setDias(d)}>{d} dias</button>)}
          </div>
        </div>
      </div>
      <Estado c={c} linhas={6}>{(f) => <Corpo f={f} />}</Estado>
    </section>
  );
}

function Corpo({ f }: { f: FunilCadastro }) {
  const topo = f.etapas[0]?.empresas ?? 0;
  const venda = f.etapas.find((e) => e.ordem === 5);
  const nota = f.etapas.find((e) => e.ordem === 6);
  const assinou = f.etapas.find((e) => e.ordem === 7);
  return (
    <>
      <div className="grid kpis">
        <Kpi rotulo="Cadastros no período" valor={num(topo)} sub={`desde ${data(f.desde)}`} />
        <Kpi rotulo="Primeira venda" valor={venda ? pct(venda.pct_do_inicio, 1) : "—"} sub={venda ? `${num(venda.empresas)} empresa(s)` : undefined} />
        <Kpi rotulo="Primeira nota" valor={nota ? pct(nota.pct_do_inicio, 1) : "—"} sub={nota ? `${num(nota.empresas)} empresa(s)` : undefined} />
        <Kpi rotulo="Assinaturas" valor={assinou ? pct(assinou.pct_do_inicio, 1) : "—"} sub={assinou ? `${num(assinou.empresas)} empresa(s)` : undefined} />
      </div>
      <div className="grid">
        <Card classe="s8 funnel" titulo="Do cadastro à assinatura" sub={`${f.dias} dias`}>
          {topo === 0 ? <p className="note">Nenhuma empresa se cadastrou neste período.</p> : (
            f.etapas.map((e) => (
              <Barra key={e.ordem} rotulo={e.etapa} v={e.empresas} max={topo} texto={e.ordem === 1 ? num(e.empresas) : `${num(e.empresas)} · ${pct(e.pct_da_anterior)}`} cor={e.etapa === f.maior_queda ? "c2" : ""} />
            ))
          )}
          {f.maior_queda ? <p className="hint">A barra laranja é a etapa em que mais empresas desistem: «{f.maior_queda}». O percentual ao lado é de quem estava na etapa anterior.</p> : null}
        </Card>
        <Card classe="s4" titulo="Critérios de leitura">
          <p className="note">{f.nota}</p>
          <p className="note" style={{ marginTop: 8 }}>«Voltou ao sistema» indica um novo acesso mais de 10 minutos após o cadastro.</p>
        </Card>
        <Card classe="s8 funnel" titulo="Do plano ao pagamento" sub={`${f.dias} dias`}>
          {!f.cobranca.some((e) => e.ordem > 1 && e.empresas > 0) ? <p className="note">Nenhuma empresa cadastrada neste período escolheu um plano ou recebeu fatura.</p> : (
            f.cobranca.map((e) => (
              <Barra key={e.ordem} rotulo={e.etapa} v={e.empresas} max={f.cobranca[0].empresas} texto={e.ordem === f.cobranca[0].ordem ? num(e.empresas) : `${num(e.empresas)} · ${pct(e.pct_da_anterior)}`} />
            ))
          )}
        </Card>
      </div>
    </>
  );
}
