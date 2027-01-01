import { useEffect, useState } from "react";
import { get, post } from "../api";
import { dec, diaCurto, hora, num, relativo } from "../format";
import { copiarTexto } from "../../../web/src/lib/copiar.ts";
import type { Erros } from "../tipos";
import { Barra, Camada, Card, Chip, ErroCaixa, Esqueleto, Estado, Grafico, Icone, Kpi, useCarga, useToast, type Carga, } from "../ui";
import type { ErroOrigem, ErrosPorDia, ErrosProblemas, IssueLigada, ProblemaDetalhe, ProblemaErro } from "./erros.tipos";
import type { IssueCriada } from "./issues.tipos";
import { SITUACAO } from "./issues";
import { ModalMotivo } from "./motivo";
import "./erros.css";

// CD-05 e CD-48: desempenho medido pela API e erros abertos no Sentry. A lista base chega primeiro; origem, versão, empresas e
// issue vêm de rotas próprias e só completam as linhas.

const ORIGEM: Record<ErroOrigem, string> = { api: "API", interface: "Interface", tarefas: "Tarefas" };
const FILTROS = [["", "Todos"], ["api", "API"], ["interface", "Interface"], ["tarefas", "Tarefas"]] as const;

// sem a consulta, a falta de issue não está confirmada; «Pedir correção» continua valendo (a issue existente é devolvida)
const NAO_CONSULTADO = "Vínculo com issue não consultado";

// o filtro fica no endereço (#erros?origem=api), para recarregar e compartilhar o mesmo recorte
const origemDoEndereco = (): "" | ErroOrigem => {
  const o = new URLSearchParams(location.hash.split("?")[1] ?? "").get("origem");
  return FILTROS.find(([v]) => v === o)?.[0] ?? "";
};

type Linha = Pick<ProblemaErro, "codigo" | "titulo" | "local" | "eventos" | "usuarios_afetados" | "visto_por_ultimo" | "link"> & { extra?: ProblemaErro };

export function ErrosTela() {
  const c = useCarga(() => get<Erros>("/plataforma/erros"), [], 30_000);
  return (
    <section className="scr err" aria-labelledby="h-err">
      <div className="page-head">
        <div><h1 id="h-err">Erros e desempenho</h1></div>
        <div className="actions">{c.dados?.sentry.problemas[0]?.link ? <a className="btn sm" href={c.dados.sentry.problemas[0].link} target="_blank" rel="noreferrer">Abrir no Sentry</a> : null}</div>
      </div>
      <Estado c={c} linhas={6}>{(e) => <Corpo e={e} />}</Estado>
    </section>
  );
}

function Corpo({ e }: { e: Erros }) {
  const maxRota = Math.max(...e.rotas_lentas.map((r) => r.p95_ms), 1);
  return (
    <>
      <div className="grid kpis">
        <Kpi rotulo="Requisições por minuto" valor={num(e.requisicoes_por_minuto)} sub={`pico de ${num(e.pico_requisicoes_por_minuto)} · ${num(e.agora.requisicoes)} neste minuto`} />
        <Kpi rotulo="Tempo de resposta p50" valor={num(e.p50_ms)} unidade="ms" sub="medido desde a última publicação" />
        <Kpi rotulo="Tempo de resposta p95" valor={num(e.p95_ms)} unidade="ms" sub={<span className={`delta ${e.p95_ms <= 500 ? "up" : "down"}`}>{e.p95_ms <= 500 ? "dentro da meta" : "acima da meta"}</span>} />
        <Kpi rotulo="Erros 5xx" valor={dec(e.taxa_5xx_pct)} unidade="%" sub="na última hora" />
      </div>
      <div className="grid">
        <Card classe="s7" titulo="Requisições por minuto" sub="24 horas">
          {e.serie_24h.length < 2 ? <p className="note">O histórico é exibido após alguns minutos de coleta.</p> : (
            <Grafico tipo="line" altura={200} rotulos={e.serie_24h.map((p) => hora(p.em))} series={[{ nome: "Req/min", cor: "--c1", v: e.serie_24h.map((p) => p.requisicoes) }]} />
          )}
        </Card>
        <Card classe="s5" titulo="Rotas mais lentas" sub="p95">
          {e.rotas_lentas.length === 0 ? <p className="note">Nenhuma rota com requisições suficientes.</p> : e.rotas_lentas.map((r) => <Barra key={r.rota} rotulo={r.rota} v={r.p95_ms} max={maxRota} cor="c2" texto={`${num(r.p95_ms)} ms`} />)}
        </Card>
      </div>
      <Problemas s={e.sentry} />
      {e.sentry.configurado ? <PorDia /> : null}
    </>
  );
}

function Problemas({ s }: { s: Erros["sentry"] }) {
  const [origem, setOrigem] = useState(origemDoEndereco);
  const [aberto, setAberto] = useState<string | null>(null);
  const [pedido, setPedido] = useState<string | null>(null);
  const [versaoDaIssue, setVersaoDaIssue] = useState(0);
  // o botão «Pedir correção» some depois da issue aberta: o foco vai para o controle que continua no mesmo lugar
  const [focar, setFocar] = useState("");
  useEffect(() => {
    if (!focar) return;
    document.querySelector<HTMLElement>(focar)?.focus();
    setFocar("");
  }, [focar]);
  const toast = useToast();
  const x = useCarga(
    () => (s.configurado ? get<ErrosProblemas>(`/plataforma/erros/problemas?origem=${origem || "todos"}`).then((r) => ({ ...r, origem })) : Promise.resolve(undefined)),
    [origem, s.configurado],
    60_000,
  );
  useEffect(() => {
    history.replaceState(null, "", origem ? `#erros?origem=${origem}` : "#erros");
  }, [origem]);

  if (!s.configurado) {
    return (
      <Card titulo="Problemas abertos no Sentry" plano>
        <div className="err-caixa"><div className="empty"><b>Sentry não configurado</b><p>Informe NITROUS_SENTRY_API_TOKEN, NITROUS_SENTRY_ORG e NITROUS_SENTRY_PROJECT (token só de leitura) para listar os problemas aqui e receber aviso de erro novo.</p></div></div>
      </Card>
    );
  }

  // a resposta de outro filtro não serve: enquanto a nova não chega, a lista mostra o carregamento
  const extra = x.dados?.origem === origem ? x.dados : undefined;
  const porCodigo = new Map(extra?.itens.map((p) => [p.codigo, p]));
  const linhas: Linha[] | undefined = origem
    ? extra?.itens.map((p) => ({ ...p, extra: p }))
    : s.problemas.map((p) => ({ ...p, extra: porCodigo.get(p.codigo) }));
  const empresas = extra?.empresas_visivel ?? true;
  const versao = extra?.versao_visivel ?? true;
  const falhou = !extra && !x.carregando && x.erro !== undefined;
  const semResposta = origem ? extra && !extra.disponivel : !s.disponivel;
  const semTarefas = origem === "tarefas" && extra?.tarefas_incompleta;
  const pendente = <span className="muted">{falhou ? "Não informado" : "Carregando…"}</span>;

  return (
    <Card titulo="Problemas abertos no Sentry" acao={s.atualizado_em ? <span className="muted err-quando">atualizado {relativo(s.atualizado_em)}</span> : undefined} plano>
      <div className="toolbar">
        <div className="seg err-seg" role="group" aria-label="Origem do erro">
          {FILTROS.map(([v, r]) => <button key={v} type="button" aria-pressed={origem === v} onClick={() => setOrigem(v)}>{r}</button>)}
        </div>
        {extra && origem ? <span className="muted num" aria-live="polite">{num(extra.total)} {extra.total === 1 ? "problema" : "problemas"}</span> : null}
      </div>
      {extra?.tarefas_incompleta ? <p className="note err-nota" role="status">Não foi possível separar os erros de tarefas em segundo plano: parte deles pode aparecer em API ou Interface.</p> : null}
      {extra && !extra.issues_configurado ? <p className="note err-nota">Para pedir correção por esta tela, falta a variável NITROUS_GITHUB_ISSUES_TOKEN no servidor.</p> : null}
      {falhou ? <div className="err-caixa"><ErroCaixa erro={x.erro} tentar={x.recarregar} /></div> : null}
      {!linhas ? (
        falhou ? null : <div className="err-caixa"><Esqueleto linhas={4} /></div>
      ) : linhas.length === 0 ? (
        <div className="err-caixa"><div className="empty">
          <b>{semResposta ? "Sentry sem resposta" : semTarefas ? "Erros de tarefas não consultados" : origem ? `Nenhum problema aberto em ${ORIGEM[origem]}` : "Nenhum problema aberto"}</b>
          <p>{semResposta || semTarefas ? "O console tentará novamente em instantes." : "Nenhum problema pendente no Sentry."}</p>
        </div></div>
      ) : (
        <div className="tw stack">
          <table className="tbl-cards">
            <thead><tr><th>Problema</th><th className="r">Usuários afetados</th><th className="r">Eventos (24 h)</th>{empresas ? <th className="r">Empresas afetadas</th> : null}{versao ? <th>Versão</th> : null}<th>Issue no GitHub</th><th className="r">Ações</th></tr></thead>
            <tbody>
              {linhas.map((p) => (
                <tr key={p.codigo} data-codigo={p.codigo}>
                  <td className="err-titulo">
                    <b>{p.titulo}</b>
                    <span className="sub">
                      {p.link ? <a className="mono" href={p.link} target="_blank" rel="noreferrer">{p.codigo}</a> : <span className="mono">{p.codigo}</span>}
                      {p.extra ? ` · ${ORIGEM[p.extra.origem]}` : ""}{p.local ? ` · ${p.local}` : ""} · {relativo(p.visto_por_ultimo)}
                    </span>
                  </td>
                  <td className="r num" data-l="Usuários afetados">{num(p.usuarios_afetados)}</td>
                  <td className="r num" data-l="Eventos (24 h)">{num(p.eventos)}</td>
                  {empresas ? <td className="r num" data-l="Empresas afetadas">{p.extra ? <Empresas p={p.extra} /> : pendente}</td> : null}
                  {versao ? <td data-l="Versão">{p.extra ? <Versao p={p.extra} /> : pendente}</td> : null}
                  <td data-l="Issue no GitHub">{!p.extra ? pendente : p.extra.issue ? <Issue i={p.extra.issue} /> : <span className="muted">{p.extra.issue_nao_consultada ? NAO_CONSULTADO : "Sem issue vinculada"}</span>}</td>
                  <td className="r err-acoes">
                    {p.extra ? <button type="button" className="btn sm" aria-label={`Ver detalhe do problema ${p.codigo}`} onClick={() => setAberto(p.codigo)}>Ver detalhe</button> : null}
                    {p.extra && !p.extra.issue && extra?.issues_configurado ? <button type="button" className="btn sm primary" aria-label={`Pedir correção do problema ${p.codigo}`} onClick={() => setPedido(p.codigo)}>Pedir correção</button> : null}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {semResposta && linhas?.length ? <p className="note err-nota" role="status"><Chip tom="warn">Sentry sem resposta</Chip> Exibindo o último resultado.</p> : null}
      <p className="note err-nota">A execução das tarefas em segundo plano é acompanhada em <a href="#filas">Filas e tarefas</a>.</p>

      <Camada aberta={aberto !== null} fechar={() => setAberto(null)} tipo="drawer" rotuloId="dr-err">
        {aberto ? <Detalhe key={`${aberto}-${versaoDaIssue}`} codigo={aberto} fechar={() => setAberto(null)} pedir={extra?.issues_configurado ? () => setPedido(aberto) : undefined} /> : null}
      </Camada>
      {pedido ? (
        <ModalMotivo
          id="m-correcao"
          titulo="Pedir correção"
          texto={`É aberta no GitHub uma issue do problema ${pedido}, com as etiquetas «bug» e «sentry», sem nomes de empresas ou de pessoas.`}
          botao="Abrir issue"
          fechar={() => setPedido(null)}
          aoConfirmar={async (motivo) => {
            const alvo = aberto ? ".drawer.on [data-foco]" : `tr[data-codigo="${pedido}"] .err-acoes button`;
            const r = await post<IssueCriada>(`/plataforma/erros/problemas/${encodeURIComponent(pedido)}/correcao`, { motivo });
            setPedido(null);
            setVersaoDaIssue((n) => n + 1);
            toast(`Issue nº ${r.numero} aberta`);
            setFocar(alvo);
            x.recarregar();
          }}
        />
      ) : null}
    </Card>
  );
}

// «Não informada» é a etiqueta que o evento não tem; leitura que falhou e valor de leitura anterior dizem o que são
const Anterior = ({ em }: { em?: string }) => (em ? <span className="sub">lido {relativo(em)}</span> : null);
const NaoLido = () => <span className="muted">Não foi possível ler</span>;

function Versao({ p }: { p: ProblemaErro }) {
  if (p.versao_falhou) return <NaoLido />;
  return <>{p.versao ? <span className="mono err-quebra">{p.versao}</span> : <span className="muted">Não informada</span>}<Anterior em={p.versao_lida_em} /></>;
}

function Empresas({ p }: { p: ProblemaErro }) {
  if (p.empresas_falhou) return <NaoLido />;
  return <>{p.empresas ? `${num(p.empresas)}${p.empresas_mais ? " ou mais" : ""}` : <span className="muted">Não informado</span>}<Anterior em={p.empresas_lida_em} /></>;
}

function Issue({ i }: { i: IssueLigada }) {
  return (
    <span className="err-issue">
      <a href={i.url} target="_blank" rel="noreferrer">Issue {i.numero}</a>
      {i.situacao ? <Chip tom={SITUACAO[i.situacao].tom}>{SITUACAO[i.situacao].rotulo}</Chip> : null}
    </span>
  );
}

// o detalhe só é lido quando a gaveta abre
function Detalhe({ codigo, fechar, pedir }: { codigo: string; fechar: () => void; pedir?: () => void }) {
  const c = useCarga(() => get<ProblemaDetalhe>(`/plataforma/erros/problemas/${encodeURIComponent(codigo)}`), [codigo]);
  const d = c.dados;
  return (
    <>
      <div className="dr-h">
        <div className="err-dr-titulo">
          <div className="mono muted">{codigo}</div>
          <h2 id="dr-err">{d ? d.titulo : "Detalhe do problema"}</h2>
          {d ? <div className="err-chips"><Chip>{ORIGEM[d.origem]}</Chip>{d.issue?.situacao ? <Chip tom={SITUACAO[d.issue.situacao].tom}>{SITUACAO[d.issue.situacao].rotulo}</Chip> : null}</div> : null}
        </div>
        <button type="button" className="icon-btn" onClick={fechar} aria-label="Fechar" data-foco><Icone nome="x" /></button>
      </div>
      <div className="dr-b">
        <Conteudo c={c} pedir={pedir} />
      </div>
    </>
  );
}

function Conteudo({ c, pedir }: { c: Carga<ProblemaDetalhe>; pedir?: () => void }) {
  const toast = useToast();
  const copiar = async (id: string) => {
    toast((await copiarTexto(id)) ? "Identificador da requisição copiado" : "Não foi possível copiar. Selecione o identificador e copie manualmente.");
  };
  return (
    <Estado c={c} linhas={5}>{(d) => (
      <>
        <dl className="kv">
          <dt>Última ocorrência</dt><dd>{relativo(d.visto_por_ultimo)}</dd>
          <dt>Eventos (24 h)</dt><dd>{num(d.eventos)}</dd>
          <dt>Usuários afetados</dt><dd>{num(d.usuarios_afetados)}</dd>
          {d.versao_visivel ? <><dt>Versão</dt><dd><Versao p={d} /></dd></> : null}
          <dt>Local</dt><dd>{d.local || "Não informado"}</dd>
          {d.tarefa ? <><dt>Tarefa em segundo plano</dt><dd>{d.tarefa}</dd></> : null}
        </dl>
        <div>
          <h3>Requisição do último evento</h3>
          {!d.evento_disponivel ? <p className="note">Não foi possível ler o último evento no Sentry.</p> : d.requisicao_id ? (
            <div className="err-requisicao">
              <code className="mono">{d.requisicao_id}</code>
              <button type="button" className="btn sm" onClick={() => copiar(d.requisicao_id!)}>Copiar identificador</button>
            </div>
          ) : <p className="note">O evento não registrou o identificador da requisição.</p>}
        </div>
        {d.empresas_visivel ? (
          <div>
            <h3>Empresas afetadas</h3>
            {d.empresas_falhou ? <p className="note">Não foi possível ler as empresas no Sentry.</p> : d.empresas_nomes.length === 0 ? <p className="note">Não informado.</p> : (
              <>
                <ul className="err-empresas">{d.empresas_nomes.map((n, i) => <li key={i}>{n}</li>)}</ul>
                {d.empresas_mais ? <p className="note">Há mais empresas além das listadas.</p> : null}
              </>
            )}
            {d.empresas_lida_em ? <p className="note">Lido {relativo(d.empresas_lida_em)}.</p> : null}
          </div>
        ) : null}
        <div>
          <h3>Correção</h3>
          {d.issue ? <Issue i={d.issue} /> : <p className="note">{d.issue_nao_consultada ? NAO_CONSULTADO : "Sem issue vinculada"}.</p>}
          <div className="err-botoes">
            {!d.issue && pedir ? <button type="button" className="btn primary" onClick={pedir}>Pedir correção</button> : null}
            {d.link ? <a className="btn" href={d.link} target="_blank" rel="noreferrer">Abrir no Sentry</a> : null}
          </div>
        </div>
      </>
    )}</Estado>
  );
}

function PorDia() {
  const c = useCarga(() => get<ErrosPorDia>("/plataforma/erros/por-dia"), [], 300_000);
  // sem permissão de leitura das contagens, o cartão não aparece
  if (c.dados && !c.dados.visivel) return null;
  return (
    <Card titulo="Eventos recebidos pelo Sentry por dia" sub="últimos 14 dias, com avisos e relatórios de segurança do navegador">
      <Estado c={c} linhas={4}>{(d) => <Contagem d={d} />}</Estado>
    </Card>
  );
}

function Contagem({ d }: { d: ErrosPorDia }) {
  if (d.dias.length === 0) {
    return <p className="note">{d.disponivel ? "Nenhuma contagem disponível para o período." : "Não informado: o Sentry não respondeu. O console tentará novamente em instantes."}</p>;
  }
  // a origem sem leitura fica fora do gráfico e aparece como «Não informado», nunca como zero
  const series = [{ nome: "API", cor: "--c1", v: d.api }, { nome: "Interface", cor: "--c2", v: d.interface }];
  const lidas = series.flatMap((s) => (s.v ? [{ nome: s.nome, cor: s.cor, v: s.v }] : []));
  const faltam = series.filter((s) => !s.v).map((s) => s.nome);
  return (
    <>
      {!d.disponivel && d.atualizado_em ? <p className="note" role="status"><Chip tom="warn">Sentry sem resposta</Chip> Contagem lida {relativo(d.atualizado_em)}.</p> : null}
      {faltam.length ? <p className="note">{faltam.join(" e ")}: contagem não informada.</p> : null}
      <div className="legend">{lidas.map((s) => <span key={s.nome}><i style={{ background: `var(${s.cor})` }} />{s.nome}</span>)}</div>
      <Grafico tipo="stack" altura={200} rotulos={d.dias.map(diaCurto)} series={lidas} />
      <details className="err-numeros">
        <summary>Ver os números por dia</summary>
        <div className="tw">
          <table>
            <thead><tr><th>Dia</th>{series.map((s) => <th key={s.nome} className="r">{s.nome}</th>)}</tr></thead>
            <tbody>{d.dias.map((dia, i) => <tr key={dia}><td className="num">{diaCurto(dia)}</td>{series.map((s) => <td key={s.nome} className="r num">{s.v ? num(s.v[i] ?? 0) : "Não informado"}</td>)}</tr>)}</tbody>
          </table>
        </div>
      </details>
    </>
  );
}
