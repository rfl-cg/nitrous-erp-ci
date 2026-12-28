import { get } from "../api";
import { diaCurto, num, pct, relativo } from "../format";
import type { UsoProduto } from "../tipos";
import { Barra, Card, Chip, Estado, Grafico, Icone, Kpi, useCarga } from "../ui";

export function UsoTela() {
  const c = useCarga(() => get<UsoProduto>("/plataforma/uso"), [], 300_000);
  return (
    <section className="scr" aria-labelledby="h-uso">
      <div className="page-head"><div><div className="eyebrow">CD-09 · prioridades de investimento e de contato</div><h1 id="h-uso">Uso do produto</h1></div></div>
      <Estado c={c} linhas={6}>{(u) => <Corpo u={u} />}</Estado>
    </section>
  );
}

function Corpo({ u }: { u: UsoProduto }) {
  const max = Math.max(1, ...u.modulos.map((m) => m.eventos));
  return (
    <>
      <div className="grid kpis">
        <Kpi rotulo="Usuários ativos hoje" valor={num(u.usuarios_hoje)} sub={`${num(u.usuarios_7_dias)} em 7 dias`} />
        <Kpi rotulo="Usuários ativos (30 dias)" valor={num(u.usuarios_30_dias)} />
        <Kpi rotulo="Empresas ativas (7 dias)" valor={num(u.empresas_7_dias)} sub={`de ${num(u.empresas_ativas_ou_em_teste)} ativas ou em teste`} />
        <Kpi rotulo="Empresas em risco" valor={num(u.em_risco.length)} sub={`queda de uso de 40% ou mais em ${u.janela_dias} dias`} />
      </div>
      <div className="grid">
        <Card classe="s7" titulo="Usuários ativos por dia" sub="30 dias">
          <div className="legend"><span><i style={{ background: "var(--c1)" }} />Usuários</span><span><i style={{ background: "var(--c3)" }} />Empresas</span></div>
          <Grafico tipo="line" altura={190} rotulos={u.por_dia.map((d) => diaCurto(d.dia))} series={[{ nome: "Usuários", cor: "--c1", v: u.por_dia.map((d) => d.usuarios) }, { nome: "Empresas", cor: "--c3", v: u.por_dia.map((d) => d.empresas) }]} />
        </Card>
        <Card classe="s5" titulo="Empresas com queda de uso" sub="risco de cancelamento" plano acao={<Chip tom={u.em_risco.length ? "bad" : "ok"}>{u.em_risco.length ? `${u.em_risco.length} em risco` : "Nenhuma"}</Chip>}>
          {u.em_risco.length === 0 ? <div style={{ padding: "0 16px 16px" }}><div className="empty"><b>Nenhuma empresa em risco</b><p>Nenhuma empresa reduziu o uso em 40% ou mais.</p></div></div> : (
            <ul className="list">{u.em_risco.map((e) => (
              <li className="li" key={e.empresa_id}>
                <span className="ico bad"><Icone nome="alert" tam={16} /></span>
                <div className="mid"><b>{e.empresa}</b><span>{e.motivo} · última atividade {relativo(e.ultima_atividade)}</span></div>
              </li>
            ))}</ul>
          )}
        </Card>
      </div>
      <div className="grid">
        <Card classe="s7" titulo="Módulos mais usados" sub="30 dias · ações registradas">
          {u.modulos.length === 0 ? <p className="note">Nenhuma atividade registrada.</p> : u.modulos.map((m) => (
            <Barra key={m.modulo} rotulo={m.modulo} v={m.eventos} max={max} texto={`${num(m.eventos)} · ${pct(m.pct_empresas)} das empresas`} />
          ))}
        </Card>
        <Card classe="s5" titulo="Módulos sem uso" sub="30 dias" plano>
          {u.sem_uso.length === 0 ? <div style={{ padding: "0 16px 16px" }}><div className="empty"><b>Todos os módulos utilizados</b><p>Todos os módulos tiveram alguma atividade.</p></div></div> : (
            <ul className="list">{u.sem_uso.map((m) => (
              <li className="li" key={m}><span className="ico info"><Icone nome="chart" tam={16} /></span><div className="mid"><b>{m}</b><span>nenhuma ação registrada por nenhuma empresa</span></div></li>
            ))}</ul>
          )}
        </Card>
      </div>
      <p className="note">{u.nota}</p>
    </>
  );
}
