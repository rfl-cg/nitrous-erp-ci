import { useEffect } from "react";
import { get } from "../api";
import { brl, data, dataHora, num, relativo, usd } from "../format";
import type { Alerta, VisaoGeral } from "../tipos";
import { Card, Chip, Estado, Grafico, Icone, Kpi, rotulosDias, Spark, tomDe, useCarga } from "../ui";
import { useAcesso } from "../acesso";
import type { Receita } from "./assinaturas.tipos";

const ICONE_AREA: Record<string, string> = { vps: "clock", banco: "db", erros: "bug", fiscal: "doc", ia: "ai", empresas: "bld", dominio: "lock", chaves: "key", obrigacoes: "clock" };
const IR: Record<string, string> = { vps: "#vps", banco: "#banco", erros: "#erros", fiscal: "#fiscal", ia: "#ia", empresas: "#empresas", dominio: "#dominio", chaves: "#seguranca", obrigacoes: "#obrigacoes" };

export function Visao({ aoContarAlertas }: { aoContarAlertas: (n: number) => void }) {
  const c = useCarga(() => get<VisaoGeral>("/plataforma/visao-geral"), [], 60_000);
  const n = c.dados?.alertas.length ?? 0;
  useEffect(() => aoContarAlertas(n), [n, aoContarAlertas]);
  return (
    <section className="scr" aria-labelledby="h-visao">
      <div className="page-head">
        <div>
          <div className="eyebrow">{c.dados ? `Atualizado ${relativo(c.dados.gerado_em)} · ${dataHora(c.dados.gerado_em)}` : "Carregando…"}</div>
          <h1 id="h-visao">Visão geral</h1>
        </div>
        <div className="actions">
          <button className="btn sm" onClick={c.recarregar}>
            <Icone nome="refresh" tam={15} />
            Atualizar
          </button>
        </div>
      </div>
      <Estado c={c} linhas={6}>{(v) => <Corpo v={v} />}</Estado>
    </section>
  );
}

/** CD-10: dinheiro é só do dono (a visão geral também abre para a equipe). */
function NegocioNoMes() {
  const c = useCarga(() => get<Receita>("/plataforma/receita"), []);
  const r = c.dados;
  const dinheiro = (x?: string) => (x ? brl(Number(x)) : "—");
  return (
    <Card titulo="Negócio no mês" acao={<a className="btn sm" href="#assinaturas">Ver assinaturas</a>}>
      <Estado c={c} linhas={3}>{(r) => (r.tem_dados ? (
        <dl className="kv">
          <dt>Receita mensal recorrente</dt><dd>{dinheiro(r.recorrente)}</dd>
          <dt>Recebido no mês</dt><dd>{dinheiro(r.recebido_mes)}</dd>
          <dt>Valores em atraso</dt><dd>{dinheiro(r.em_atraso)}</dd>
          <dt>Cancelamentos no mês</dt><dd>{num(r.cancelamentos)}</dd>
        </dl>
      ) : <p className="note">Nenhuma assinatura criada. Os valores aparecem quando a primeira empresa assinar um plano.</p>)}</Estado>
      {r?.tem_dados && r.empresas_em_atraso ? <p className="hint">Empresas com fatura vencida: {num(r.empresas_em_atraso)}.</p> : null}
    </Card>
  );
}

function Corpo({ v }: { v: VisaoGeral }) {
  const { dono } = useAcesso();
  const lampada = { verde: "g", amarelo: "y", vermelho: "r" }[v.semaforo];
  const serie = v.cadastros.serie_30_dias;
  return (
    <>
      <div className="card" style={{ marginBottom: 14 }}>
        <div className="health">
          <div className="lamp" role="img" aria-label={`Semáforo: ${v.semaforo}`}>
            {["g", "y", "r"].map((k) => <i key={k} className={`${k}${k === lampada ? " on" : ""}`} />)}
          </div>
          <div>
            <h2>{v.titulo}</h2>
            <p className="t2" style={{ marginTop: 3 }}>{v.resumo}</p>
          </div>
          <div className="hlist">
            {v.saude.map((s) => <Chip key={s.nome} tom={tomDe(s.estado)} apagado={s.estado === "indisponivel"}>{s.nome}</Chip>)}
          </div>
        </div>
      </div>
      <div className="grid kpis">
        <Kpi rotulo="Empresas ativas" valor={num(v.empresas.ativas)} sub={`${num(v.empresas.em_teste)} em teste · ${num(v.empresas.suspensas)} suspensas`} />
        <div className="card kpi s3">
          <div className="kpi-l">Cadastros novos</div>
          <div className="kpi-v num">{num(v.cadastros.hoje)} <small>hoje</small></div>
          <div className="kpi-s">{num(v.cadastros.dias_7)} em 7 dias · {num(v.cadastros.dias_30)} em 30 dias</div>
          <Spark valores={serie.map((p) => p.n)} cor="--c4" />
        </div>
        <Kpi rotulo="Usuários ativos hoje" valor={num(v.usuarios_ativos_hoje)} sub="acessaram o ERP hoje" />
        <Kpi rotulo="Notas emitidas hoje" valor={num(v.notas.hoje)} sub={`${num(v.notas.rejeitadas)} rejeitadas · ${num(v.notas.em_contingencia)} em contingência`} />
        <Kpi rotulo="Vendas registradas hoje" valor={num(v.vendas.hoje)} sub={`em ${num(v.vendas.empresas)} empresas`} />
        <Kpi rotulo="Erros abertos (Sentry)" valor={v.erros.configurado ? num(v.erros.abertos) : "—"} sub={v.erros.configurado ? "problemas não resolvidos no Sentry" : "Sentry não configurado"} />
        <Kpi rotulo="Custo de IA hoje" valor={usd(v.ia.custo_hoje_usd)} sub={`${num(v.ia.empresas_no_teto)} empresa(s) no teto diário`} />
        <Kpi rotulo="Alertas pendentes" valor={num(v.alertas.length)} sub={v.alertas.some((a) => a.nivel === "critico") ? "há alerta crítico" : v.alertas.length ? "nenhum crítico" : "tudo em ordem"} />
      </div>
      {dono ? <div style={{ marginBottom: 14 }}><NegocioNoMes /></div> : null}
      <div className="grid">
        <Card classe="s7" titulo="Cadastros novos por dia" sub="últimos 30 dias">
          <Grafico tipo="bar" rotulos={rotulosDias(serie.map((p) => p.dia))} series={[{ nome: "Cadastros", cor: "--c1", v: serie.map((p) => p.n) }]} />
        </Card>
        <Card classe="s5" titulo="Alertas pendentes" acao={v.alertas.length ? <Chip tom="warn">{v.alertas.length}</Chip> : undefined} plano>
          {v.alertas.length === 0 ? (
            <div style={{ padding: "0 16px 16px" }}><div className="empty"><b>Nenhum alerta</b><p>Disco, backup, vencimentos, certificados e filas estão em ordem.</p></div></div>
          ) : (
            <ul className="list">{v.alertas.map((a, i) => <Linha key={i} a={a} />)}</ul>
          )}
        </Card>
      </div>
      <p className="note">Dados de {data(v.gerado_em)}. Os números são agregados, sem dados dos clientes finais das empresas.</p>
    </>
  );
}

function Linha({ a }: { a: Alerta }) {
  const { ve } = useAcesso();
  const destino = IR[a.area] ?? "#visao";
  const tom = a.nivel === "critico" ? "bad" : a.nivel === "atencao" ? "warn" : "info";
  return (
    <li className="li">
      <span className={`ico ${tom}`}><Icone nome={ICONE_AREA[a.area] ?? "alert"} tam={16} /></span>
      <div className="mid"><b>{a.titulo}</b><span>{a.detalhe}</span></div>
      {ve(destino.slice(1)) ? <a className="btn sm" href={destino}>Ver</a> : null}
    </li>
  );
}
