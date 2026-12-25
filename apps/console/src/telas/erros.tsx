import { get } from "../api";
import { dec, hora, num, relativo } from "../format";
import type { Erros } from "../tipos";
import { Barra, Card, Chip, Estado, Grafico, Kpi, useCarga } from "../ui";

export function ErrosTela() {
  const c = useCarga(() => get<Erros>("/plataforma/erros"), [], 30_000);
  return (
    <section className="scr" aria-labelledby="h-err">
      <div className="page-head">
        <div><div className="eyebrow">CD-05 · API · medido desde o último deploy · Sentry com cache de 5 min</div><h1 id="h-err">Erros e desempenho</h1></div>
        <div className="actions">{c.dados?.sentry.problemas[0]?.link ? <a className="btn sm" href={c.dados.sentry.problemas[0].link} target="_blank" rel="noreferrer">Abrir no Sentry</a> : null}</div>
      </div>
      <Estado c={c} linhas={6}>{(e) => <Corpo e={e} />}</Estado>
    </section>
  );
}

function Corpo({ e }: { e: Erros }) {
  const maxRota = Math.max(...e.rotas_lentas.map((r) => r.p95_ms), 1);
  const s = e.sentry;
  return (
    <>
      <div className="grid kpis">
        <Kpi rotulo="Requisições por minuto" valor={num(e.requisicoes_por_minuto)} sub={`pico de ${num(e.pico_requisicoes_por_minuto)} · ${num(e.agora.requisicoes)} neste minuto`} />
        <Kpi rotulo="Tempo de resposta p50" valor={num(e.p50_ms)} unidade="ms" />
        <Kpi rotulo="Tempo de resposta p95" valor={num(e.p95_ms)} unidade="ms" sub={<span className={`delta ${e.p95_ms <= 500 ? "up" : "down"}`}>{e.p95_ms <= 500 ? "dentro da meta" : "acima da meta"}</span>} />
        <Kpi rotulo="Erros 5xx" valor={dec(e.taxa_5xx_pct)} unidade="%" sub="na última hora" />
      </div>
      <div className="grid">
        <Card classe="s7" titulo="Requisições por minuto" sub="24 horas">
          {e.serie_24h.length < 2 ? <p className="note">O histórico aparece depois de alguns minutos de coleta.</p> : (
            <Grafico tipo="line" altura={200} rotulos={e.serie_24h.map((p) => hora(p.em))} series={[{ nome: "Req/min", cor: "--c1", v: e.serie_24h.map((p) => p.requisicoes) }]} />
          )}
        </Card>
        <Card classe="s5" titulo="Rotas mais lentas" sub="p95">
          {e.rotas_lentas.length === 0 ? <p className="note">Ainda sem rotas com requisições suficientes.</p> : e.rotas_lentas.map((r) => <Barra key={r.rota} rotulo={r.rota} v={r.p95_ms} max={maxRota} cor="c2" texto={`${num(r.p95_ms)} ms`} />)}
        </Card>
      </div>
      <Card titulo="Problemas abertos no Sentry" acao={s.atualizado_em ? <span className="muted" style={{ fontSize: 12 }}>atualizado {relativo(s.atualizado_em)}</span> : undefined} plano>
        {!s.configurado ? (
          <div style={{ padding: "0 16px 16px" }}><div className="empty"><b>Sentry não configurado</b><p>Informe NITROUS_SENTRY_API_TOKEN, NITROUS_SENTRY_ORG e NITROUS_SENTRY_PROJECT (token só de leitura) para listar os problemas aqui e receber aviso de erro novo.</p></div></div>
        ) : s.problemas.length === 0 ? (
          <div style={{ padding: "0 16px 16px" }}><div className="empty"><b>{s.disponivel ? "Nenhum problema aberto" : "Sentry sem resposta"}</b><p>{s.disponivel ? "Nada não resolvido nas últimas 24 horas." : "O console tenta de novo em instantes."}</p></div></div>
        ) : (
          <div className="tw"><table>
            <thead><tr><th>Código</th><th>Problema</th><th className="r">Usuários afetados</th><th className="r">Eventos (24 h)</th><th>Visto por último</th></tr></thead>
            <tbody>{s.problemas.map((p) => (
              <tr key={p.codigo}><td className="mono">{p.link ? <a href={p.link} target="_blank" rel="noreferrer">{p.codigo}</a> : p.codigo}</td><td><b>{p.titulo}</b><span className="sub">{p.local}</span></td><td className="r num">{num(p.usuarios_afetados)}</td><td className="r num">{num(p.eventos)}</td><td>{relativo(p.visto_por_ultimo)}</td></tr>
            ))}</tbody>
          </table>{!s.disponivel ? <p className="note" style={{ padding: "8px 16px" }}><Chip tom="warn">Sentry sem resposta</Chip> mostrando o último resultado.</p> : null}</div>
        )}
      </Card>
    </>
  );
}
