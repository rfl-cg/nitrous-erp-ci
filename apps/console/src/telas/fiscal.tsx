import { get } from "../api";
import { data, diaCurto, num, pct } from "../format";
import type { Fiscal } from "../tipos";
import { Card, Chip, Estado, Grafico, Kpi, tomDe, useCarga } from "../ui";

export function FiscalTela() {
  const c = useCarga(() => get<Fiscal>("/plataforma/fiscal"), [], 120_000);
  return (
    <section className="scr" aria-labelledby="h-fis">
      <div className="page-head"><div><div className="eyebrow">CD-06 · fiscal da plataforma · sem notas de homologação simulada</div><h1 id="h-fis">Fiscal</h1></div></div>
      <Estado c={c} linhas={6}>{(f) => <Corpo f={f} />}</Estado>
    </section>
  );
}

const FAIXA: Record<string, { rotulo: string; tom: "bad" | "warn" }> = { vencido: { rotulo: "Vencido", tom: "bad" }, "7": { rotulo: "7 dias", tom: "bad" }, "15": { rotulo: "15 dias", tom: "warn" }, "30": { rotulo: "30 dias", tom: "warn" } };

function Corpo({ f }: { f: Fiscal }) {
  const taxa = f.notas_hoje + f.rejeitadas_hoje > 0 ? (f.rejeitadas_hoje / (f.notas_hoje + f.rejeitadas_hoje)) * 100 : 0;
  return (
    <>
      <div className="grid kpis">
        <Kpi rotulo="Notas hoje" valor={num(f.notas_hoje)} sub={`NF-e ${num(f.nfe_hoje)} · NFC-e ${num(f.nfce_hoje)} · NFS-e ${num(f.nfse_hoje)}`} />
        <Kpi rotulo="Rejeitadas hoje" valor={num(f.rejeitadas_hoje)} sub={`${pct(taxa, 1)} das tentativas`} />
        <Kpi rotulo="Em contingência" valor={num(f.em_contingencia)} sub={f.em_contingencia ? `${f.empresas_em_contingencia} empresa(s)` : "nenhuma"} />
        <Kpi rotulo="Sem CSC cadastrado" valor={num(f.sem_csc.length)} sub="têm certificado, mas não emitem NFC-e" />
      </div>
      <div className="grid">
        <Card classe="s7" titulo="Notas por dia e modelo" sub="14 dias">
          <div className="legend"><span><i style={{ background: "var(--c1)" }} />NF-e</span><span><i style={{ background: "var(--c2)" }} />NFC-e</span><span><i style={{ background: "var(--c3)" }} />NFS-e</span></div>
          <Grafico tipo="stack" altura={190} rotulos={f.por_dia.map((d) => diaCurto(d.dia))} series={[{ nome: "NF-e", cor: "--c1", v: f.por_dia.map((d) => d.nfe) }, { nome: "NFC-e", cor: "--c2", v: f.por_dia.map((d) => d.nfce) }, { nome: "NFS-e", cor: "--c3", v: f.por_dia.map((d) => d.nfse) }]} />
        </Card>
        <Card classe="s5" titulo="Situação por UF" sub="emissões da plataforma em 24 h">
          {f.por_uf.length === 0 ? <p className="note">Sem emissões nas últimas 24 horas.</p> : (
            <div style={{ display: "flex", flexWrap: "wrap", gap: 8, alignContent: "flex-start" }}>
              {f.por_uf.map((u) => <span key={u.uf} className={`chip ${tomDe(u.estado)}`} title={`${u.notas_24h} notas · ${u.rejeitadas_24h} rejeitadas · ${u.contingencia} em contingência`}><b>{u.uf}</b> {u.estado === "ok" ? "No ar" : u.contingencia ? "Contingência" : "Instável"}</span>)}
            </div>
          )}
          <p className="hint">Calculado a partir das notas emitidas pela plataforma, sem consulta ao serviço da SEFAZ.</p>
        </Card>
      </div>
      <div className="grid">
        <Card classe="s6" titulo="Rejeições por código" sub="7 dias" plano>
          {f.rejeicoes_7_dias.length === 0 ? <div style={{ padding: "0 16px 16px" }}><div className="empty"><b>Nenhuma rejeição</b><p>Nenhuma nota foi rejeitada nos últimos 7 dias.</p></div></div> : (
            <div className="tw"><table>
              <thead><tr><th>Código</th><th>Motivo</th><th className="r">Notas</th><th className="r">Empresas</th></tr></thead>
              <tbody>{f.rejeicoes_7_dias.map((r) => <tr key={r.codigo}><td className="mono">{r.codigo || "—"}</td><td>{r.motivo || "sem texto"}</td><td className="r num">{num(r.notas)}</td><td className="r num">{num(r.empresas)}</td></tr>)}</tbody>
            </table></div>
          )}
        </Card>
        <Card classe="s6" titulo="Certificados A1 vencendo" acao={f.certificados_vencendo.length ? <Chip tom="warn">{f.certificados_vencendo.length} empresa(s)</Chip> : undefined} plano>
          {f.certificados_vencendo.length === 0 ? <div style={{ padding: "0 16px 16px" }}><div className="empty"><b>Nenhum certificado vencendo</b><p>{num(f.certificados_total)} certificado(s) A1 armazenados; nenhum vence em 30 dias.</p></div></div> : (
            <div className="tw"><table>
              <thead><tr><th>Empresa</th><th>Vence em</th><th>Faixa</th></tr></thead>
              <tbody>{f.certificados_vencendo.map((c, i) => (
                <tr key={i}><td><b>{c.empresa}</b><span className="sub">{c.tipo} · {data(c.valido_ate)}</span></td><td className="num">{c.dias < 0 ? `vencido há ${-c.dias} dia(s)` : `${c.dias} dia(s)`}</td><td><Chip tom={FAIXA[c.faixa]?.tom}>{FAIXA[c.faixa]?.rotulo}</Chip></td></tr>
              ))}</tbody>
            </table></div>
          )}
        </Card>
      </div>
      {f.sem_csc.length > 0 ? (
        <Card titulo="Empresas sem CSC da NFC-e" plano>
          <ul className="list">{f.sem_csc.map((e) => <li className="li" key={e.empresa_id}><div className="mid"><b>{e.empresa}</b><span>enviou o certificado, mas não cadastrou o CSC: não emite NFC-e</span></div></li>)}</ul>
        </Card>
      ) : null}
    </>
  );
}
