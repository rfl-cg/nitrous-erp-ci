import { reduzMovimento } from "../../lib/midia";
import { ArrowDown, ArrowRight, ArrowUp, CheckCircle, Minus, Warning } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { useLayoutEffect, useRef } from "react";
import { opcao } from "../adaptar";
import { contar, entrando } from "../entrada";
import { separarMoeda } from "../../lib/format";
import { BarrasH, Colunas, Fluxo, Funil, Rosca, SerieTempo, Spark, TabelaAlt, fmtPct, formatar, useLargura, type Formato, type LinhaBarra } from "../graficos";
import { hojeEmpresa } from "../periodo";
import { ImplantacaoCorpo } from "../Implantacao";
import type {
  DadosAgenda, DadosObrigacoes, DadosAniversariantes, DadosAtalhos, DadosBoletos, DadosCadastros, DadosEstoque, DadosFluxo, DadosFunil, DadosImplantacao, DadosKpi, DadosMetas, DadosRanking, DadosRosca, DadosSerie, DadosVencer,
  ItemLayout, Visual, WidgetDef,
} from "../tipos";
import { VISUAL } from "../tipos";
import { numeroAte } from "../../lib/numeros";
import { FotoProduto } from "../../ui/FotoProduto";
import { CelulaProduto } from "../../ui/LinhaProduto";
import { dataCurta, fmtMesAno } from "../../lib/datas";

export type CorpoProps = { def: WidgetDef; item: ItemLayout; dados: unknown; comparar: string; onAbrir: (rota: string) => void; onOpcao: (o: Partial<ItemLayout["opcoes"]>) => void };

const BRL = (v: number) => formatar(v, "brl");
const apenas = (b: unknown) => b as never;
const opc = (p: CorpoProps, id: string) => opcao(p.def, p.item.opcoes, id);
/** Comparação efetiva: a do widget ou, em «herdar», a do painel. */
const comparacao = (p: CorpoProps) => { const o = opc(p, "comparar"); return o && o !== "herdar" ? o : p.comparar; };

function Vazio({ msg, cta }: { msg: string; cta?: [string, string] }) {
  return <div className="pn-vazio"><b>{msg}</b>A movimentação aparecerá aqui.{cta && <><br /><Link to={apenas(cta[1])} className="btn">{cta[0]}</Link></>}</div>;
}
const CTA: Record<string, [string, string]> = { Vendas: ["Criar a primeira venda", "/vendas/novo"], Financeiro: ["Criar uma conta", "/financeiro/contas-a-receber/novo"] };

function Delta({ atual, anterior, inverter }: { atual: number; anterior: number; inverter?: boolean }) {
  if (!anterior || !isFinite(anterior)) return null;
  const p = ((atual - anterior) / anterior) * 100;
  const sobe = p > 0.05, desce = p < -0.05;
  const bom = inverter ? desce : sobe, ruim = inverter ? sobe : desce;
  const Ic = sobe ? ArrowUp : desce ? ArrowDown : Minus;
  return <span className={`pn-delta ${bom ? "up" : ruim ? "down" : "flat"}`}><Ic className="ic" style={{ width: 11, height: 11 }} weight="bold" />{sobe ? "+" : ""}{fmtPct(p)}</span>;
}

/** Separa «R$» do número nos formatos em reais (`separarMoeda`, também usado nos `.stat` das listas). */
const partes = (v: number, f: Formato) => { const t = formatar(v, f); return f === "brl" || f === "brl2" ? separarMoeda(t) : { sinal: "", moeda: "", num: t }; };

/** Valor do indicador. Na primeira carga do Painel conta do zero (sem «reduzir movimento»); depois só troca. */
function Valor({ v, formato }: { v: number; formato: Formato }) {
  const ref = useRef<HTMLSpanElement>(null);
  const parar = useRef<((restaurar?: boolean) => void) | null>(null);
  const { sinal, moeda, num } = partes(v, formato);
  useLayoutEffect(() => {
    if (ref.current && entrando() && !reduzMovimento()) parar.current = contar(ref.current, Math.abs(v), (x) => partes(v < 0 ? -x : x, formato).num); // o sinal fica no texto de int e pct
    return () => parar.current?.(true);
  }, []); // eslint-disable-line react-hooks/exhaustive-deps -- só na montagem (primeira carga)
  const antes = useRef(v);
  useLayoutEffect(() => {
    if (antes.current === v) return;
    antes.current = v;
    // parou no meio da contagem: grava o número certo (o React não reescreve se o texto novo for igual ao de antes)
    if (parar.current) { parar.current(); parar.current = null; const no = ref.current?.firstChild; if (no) no.nodeValue = num; }
  }, [v]); // eslint-disable-line react-hooks/exhaustive-deps -- num deriva de v
  return <>{sinal}{moeda && <span className="cur">{moeda}</span>}<span ref={ref}>{num}</span></>;
}

function Kpi(p: CorpoProps) {
  const { item, dados, def } = p;
  const d = dados as DadosKpi;
  const [ref, w] = useLargura<HTMLDivElement>(80);
  const comp = comparacao(p);
  const compara = comp !== "nenhum" && !!d.anterior;
  const rotulo = comp === "ano_passado" ? `vs. mesmo período de ${hojeEmpresa().getFullYear() - 1}` : "vs. período anterior";
  const semMovimento = d.valor === 0 && !d.sub && (!d.serie || d.serie.every((v) => v === 0)) && def.categoria === "Vendas";
  return (
    <div ref={ref}>
      <div className={`pn-kpi-v num ${((def.tipo === "kpi_atraso" && d.valor > 0) || (def.tipo === "kpi_capital_giro" && d.valor < 0)) ? "perigo" : ""}`}>{semMovimento || d.semValor ? "—" : <Valor v={d.valor} formato={d.formato} />}</div>
      {semMovimento && <div className="pn-sub">Sem movimento no período</div>}
      {compara && <div className="pn-foot"><Delta atual={d.valor} anterior={d.anterior as number} inverter={d.inverter} /><span className="vs">{rotulo}</span></div>}
      {d.lucro ? <div className="pn-sub">Venda {formatar(d.lucro.venda, "brl2")} − custo {formatar(d.lucro.custo, "brl2")}
        <dl className="pn-lucro-taxas">
          <div><dt>Markup</dt><dd>{d.lucro.markup === null ? "—" : fmtPct(d.lucro.markup)}</dd><small>lucro ÷ custo</small></div>
          <div><dt>Margem</dt><dd>{d.lucro.margem === null ? "—" : fmtPct(d.lucro.margem)}</dd><small>lucro ÷ venda</small></div>
        </dl>
      </div> : d.sub && <div className={`pn-sub ${d.sub_perigo && /vencid/i.test(d.sub) ? "pn-perigo" : ""}`}>{d.sub}</div>}
      {d.inativos && <div className="pn-sub">
        Sem comprar há {d.inativos.dias} dias ou mais
        <div><b>{fmtPct(d.inativos.taxa)} de churn</b>{d.inativos.variacao != null && ` · ${d.inativos.variacao > 0 ? "+" : ""}${numeroAte(d.inativos.variacao, 1)} p.p.`}</div>
        <div>{formatar(d.inativos.perdido, "brl2")} deixaram de comprar</div>
      </div>}
      {!!d.componentes?.length && <ComponentesKpi dados={d} compacto={item.tamanho === "S"} onAbrir={p.onAbrir} />}
      {d.serie && d.serie.length > 1 && opc(p, "minigrafico") !== "nenhum" && (
        <Spark valores={d.serie.slice(-60)} rotulos={d.serieRotulos?.slice(-60)} fmt={(v) => formatar(v, d.formato)} w={w} h={item.tamanho === "M" ? 84 : 38}
          tipo={opc(p, "minigrafico") === "linha" ? "linha" : "barras"} rotulo={opc(p, "minigrafico") === "linha" ? undefined : "Tendência no período; a última barra é o período atual"} />
      )}
    </div>
  );
}

function ComponentesKpi({ dados, compacto, onAbrir }: { dados: DadosKpi; compacto: boolean; onAbrir: (rota: string) => void }) {
  const max = Math.max(1, ...(dados.componentes ?? []).map(c => Math.abs(c.valor)));
  const lista = <dl className="pn-kpi-componentes">
    {dados.componentes?.map(({ rotulo, valor, detalhe, rota }) => (
      <div key={rotulo}>
        <dt>{rota ? <button type="button" className="pn-ir" onClick={() => onAbrir(rota)}>{rotulo}</button> : rotulo}
          {detalhe && <small>{detalhe}</small>}
          <progress aria-label={rotulo} value={Math.abs(valor)} max={max} />
        </dt>
        <dd className="num">{formatar(valor, dados.formato)}</dd>
      </div>
    ))}
  </dl>;
  const formula = <div className="pn-sub">Caixa + receber + estoque − pagar = {formatar(dados.valor, dados.formato)}</div>;
  return compacto ? <>{formula}<details><summary className="pn-ir">Detalhe</summary>{lista}</details></> : <>{lista}{formula}</>;
}

function Serie(p: CorpoProps) {
  const d = p.dados as DadosSerie;
  if (opc(p, "grafico") !== "tabela" && (d.atual.length === 0 || d.atual.every((v) => v === 0))) return <Vazio msg="Ainda não há dados" cta={CTA.Vendas} />;
  return <SerieTempo rotulos={d.rotulos} dicas={d.dicas} atual={d.atual} anterior={comparacao(p) === "nenhum" ? null : d.anterior} nome={d.nome} formato={d.formato} nomeAnterior={d.nome_anterior} altura={p.item.tamanho === "L" ? 236 : 190} tipo={(opc(p, "grafico") || "area") as "area"} />;
}

function Barras(p: CorpoProps) {
  const { item, dados, onAbrir } = p;
  const d = dados as DadosRanking;
  if (!d.linhas.length) return <Vazio msg="Sem dados no período" cta={CTA[p.def.categoria]} />;
  const fmt = (v: number) => formatar(v, d.formato);
  if (opc(p, "grafico") === "tabela") return <TabelaAlt colunas={["Item", d.coluna]} linhas={d.linhas.map((l) => [l.foto === undefined ? l.nome : <CelulaProduto foto={l.foto}>{l.nome}</CelulaProduto>, fmt(l.valor)])} />;
  const linhas: LinhaBarra[] = d.linhas.map((l, i) => ({
    nome: l.nome, valor: Math.max(0, l.valor), valorFmt: fmt(l.valor), rota: l.rota, foto: l.foto,
    sub: l.variacao != null ? `${l.variacao >= 0 ? "▲ +" : "▼ "}${fmtPct(l.variacao)}` : l.sub, cor: item.tipo === "faturamento_loja" && i > 0 ? "c2" : undefined,
  }));
  return (
    <>
      <BarrasH linhas={linhas} onAbrir={onAbrir} />
      {d.aviso && <div className="pn-rodape"><span>{d.aviso}</span></div>}
      {d.total != null && <div className="pn-rodape"><span>Total</span><b className="num">{fmt(d.total)}</b></div>}
    </>
  );
}

function Semana(p: CorpoProps) {
  const d = p.dados as DadosRanking;
  if (d.linhas.every((l) => l.valor === 0)) return <Vazio msg="Ainda não há dados" cta={CTA.Vendas} />;
  return <Colunas itens={d.linhas.map((l) => ({ rotulo: l.nome, valor: l.valor }))} tipo={opc(p, "grafico") === "tabela" ? "tabela" : "barras"} nome={d.coluna} valorFmt={(v) => formatar(v, d.formato)} />;
}

function RoscaW(p: CorpoProps) {
  const { dados, onAbrir } = p;
  const d = dados as DadosRosca;
  const fmt = (v: number) => formatar(v, d.formato);
  if (!d.itens.length || d.total === 0) return <Vazio msg="Ainda não há dados" cta={CTA[p.def.categoria]} />;
  const fatias = d.itens.map((i) => ({ rotulo: i.rotulo, valor: i.valor, valorFmt: fmt(i.valor), tom: i.tom, rota: i.rota }));
  const g = opc(p, "grafico");
  if (g === "tabela") return <TabelaAlt colunas={["Item", "Valor", "%"]} linhas={fatias.map((f) => [f.rotulo, f.valorFmt, fmtPct(d.total > 0 ? (f.valor / d.total) * 100 : 0, 0)])} />;
  if (g === "barras") return <BarrasH onAbrir={onAbrir} linhas={fatias.map((f) => ({ nome: f.rotulo, valor: f.valor, valorFmt: f.valorFmt, sub: fmtPct(d.total > 0 ? (f.valor / d.total) * 100 : 0, 0), rota: f.rota }))} />;
  return <Rosca fatias={fatias} total={d.total} centro={fmt(d.total)} centroSub={d.formato === "int" ? "notas" : "total"} onAbrir={onAbrir} />;
}

function FunilW({ dados, onAbrir }: CorpoProps) {
  const d = dados as DadosFunil;
  const cores = ["var(--pn-c1)", "var(--pn-c3)", "var(--pn-c4)"];
  return (
    <>
      <Funil etapas={d.etapas.map((e, i) => ({ ...e, cor: cores[i % 3], rota: "/orcamentos" }))} onAbrir={onAbrir} />
      <div className="pn-rodape"><span>Fora do funil: <b>{d.recusados}</b> recusados · <b>{d.vencidos}</b> vencidos</span></div>
    </>
  );
}

const ABAS = [{ id: "vencidas", rotulo: "Vencidas" }, { id: "hoje", rotulo: "Hoje" }, { id: "proximos", rotulo: "Próximos dias" }];
function Vencer(p: CorpoProps) {
  const { dados, onAbrir, onOpcao } = p;
  const d = dados as DadosVencer;
  const rota = d.lado === "pagar" ? "/financeiro/contas-a-pagar" : "/financeiro/contas-a-receber";
  return (
    <>
      <div className="pn-abas" role="group" aria-label="Vencimento">
        {ABAS.map((a) => <button key={a.id} type="button" aria-pressed={d.aba === a.id} onClick={() => onOpcao({ aba: a.id })}>{a.rotulo}</button>)}
      </div>
      {d.itens.length === 0 ? <div className="pn-vazio"><b>Nenhum registro</b>Nenhuma conta {d.aba === "vencidas" ? "vencida" : d.aba === "hoje" ? "vence hoje" : "nos próximos dias"}.</div> : d.itens.map((i, k) => (
        <button key={k} type="button" className="pn-item" onClick={() => onAbrir(rota)}>
          <span className="mid"><span className="l1">{i.descricao}</span><span className="l2">{i.dias < 0 ? `${-i.dias} dia${-i.dias > 1 ? "s" : ""} de atraso` : i.dias === 0 ? "vence hoje" : `vence em ${i.dias} dia${i.dias > 1 ? "s" : ""}`}</span></span>
          <span className="r num">{formatar(i.valor, "brl2")}</span>
          {i.dias < 0 ? <span className="pn-badge danger">Vencida</span> : i.dias === 0 ? <span className="pn-badge warn">Hoje</span> : null}
        </button>
      ))}
      <div className="pn-rodape"><span>{d.lado === "receber" ? "A receber" : "A pagar"} · {d.total} conta{d.total === 1 ? "" : "s"}</span><b className="num">{formatar(d.soma, "brl2")}</b></div>
    </>
  );
}

function FluxoW(p: CorpoProps) {
  const d = p.dados as DadosFluxo;
  if (!d.saldo.length) return <Vazio msg="Sem lançamentos previstos" cta={CTA.Financeiro} />;
  return (
    <>
      <Fluxo {...d} tipo={opc(p, "grafico") === "tabela" ? "tabela" : "barras"} />
      <div className="pn-sub">Saldo projetado em {d.horizonte} dias: <b>{BRL(d.saldo[d.saldo.length - 1])}</b> · sem contar vendas futuras</div>
    </>
  );
}

function Boletos({ dados, onAbrir }: CorpoProps) {
  const d = dados as DadosBoletos;
  return (
    <div className="pn-cards3" style={{ gridTemplateColumns: "repeat(2, 1fr)" }}>
      {d.itens.map((i) => (
        <button key={i.id} type="button" className={`pn-mini ${i.id === "vencidos" && i.qtd > 0 ? "danger" : ""}`} onClick={() => onAbrir("/financeiro/boletos")}>
          <div className="k">{i.rotulo}</div><div className="n num">{i.qtd}</div><div className="k num">{formatar(i.soma, "brl")}</div>
        </button>
      ))}
    </div>
  );
}

function Estoque(p: CorpoProps) {
  const d = p.dados as DadosEstoque;
  const zerado = d.lista === "zerado";
  return (
    <>
      <div className="pn-cards3" style={{ gridTemplateColumns: "1fr" }}>
        <div className={`pn-mini ${zerado ? "danger" : "warn"}`}><div className="k">{zerado ? "Zerados" : "Abaixo do mínimo"}</div><div className="n num">{d.total}</div></div>
      </div>
      {d.itens.length === 0 ? <div className="pn-vazio"><b>Nenhum item</b>{zerado ? "Nenhum produto zerado." : "Tudo acima do mínimo."}</div> : d.itens.map((i, k) => (
        <button key={k} type="button" className="pn-item" onClick={() => p.onAbrir("/itens/produtos")}>
          <FotoProduto id={i.foto} w={96} className="cp-foto-mini" />
          <span className="mid"><span className="l1">{i.nome}</span><span className="l2">mínimo {numeroAte(i.minimo, 3)}</span>
            <span className="pn-bar-t" style={{ display: "block", marginTop: 4, height: 5 }}><i className={i.atual <= 0 ? "c2" : ""} data-cresce="x" style={{ display: "block", transform: `scaleX(${Math.max(0.03, i.minimo ? Math.min(1, Math.max(0, i.atual) / i.minimo) : 0)})` }} /></span></span>
          <span className="r num">{numeroAte(i.atual, 3)}</span>
        </button>
      ))}
    </>
  );
}

function AgendaHoje({ dados, onAbrir }: CorpoProps) {
  const d = dados as DadosAgenda;
  return (
    <>
      <div className="pn-rodape" style={{ marginTop: 0, marginBottom: 6 }} data-testid="painel-agenda-contadores">
        <span>{d.tarefas} {d.tarefas === 1 ? "tarefa" : "tarefas"} · {d.retornos} {d.retornos === 1 ? "retorno" : "retornos"}{d.atrasados > 0 ? ` · ${d.atrasados} em atraso` : ""}</span>
      </div>
      {!d.itens.length ? <div className="pn-vazio"><b>Nenhuma pendência para hoje</b>Compromissos, tarefas e retornos do dia aparecem aqui.</div> : d.itens.map((a, i) => (
        <button key={i} type="button" className="pn-item" onClick={() => onAbrir("/agenda")} data-testid="painel-agenda-item">
          <span className="mid"><span className="l1">{a.titulo}</span>{a.sub && <span className="l2">{a.sub}</span>}</span>
          <span className="r num" style={{ fontWeight: 400, color: "var(--text-2)" }}>{a.hora || "dia"}</span>
        </button>
      ))}
    </>
  );
}

/** FIS-03: próximas obrigações fiscais (só consulta; as datas vêm do calendário do servidor). */
function Obrigacoes({ dados, onAbrir }: CorpoProps) {
  const d = dados as DadosObrigacoes;
  if (!d.itens.length) return <div className="pn-vazio"><b>Nada nos próximos 30 dias</b>Os vencimentos fiscais das suas lojas aparecem aqui.</div>;
  return (
    <>
      {d.itens.map((o, i) => (
        <button key={i} type="button" className="pn-item" onClick={() => onAbrir("/agenda")} data-testid="painel-obrigacao-item">
          <span className="mid"><span className="l1">{o.titulo}</span>{o.sub && <span className="l2">{o.sub}</span>}</span>
          <span className="r num" style={{ fontWeight: 400, color: "var(--text-2)" }}>{dataCurta(o.data)}</span>
        </button>
      ))}
      <div className="pn-rodape"><span>{d.total > d.itens.length ? `Mais ${d.total - d.itens.length} nos próximos 30 dias · ` : ""}Confira com a sua contabilidade</span></div>
    </>
  );
}

function Aniversariantes({ dados, onAbrir }: CorpoProps) {
  const d = dados as DadosAniversariantes;
  if (!d.itens.length) return <div className="pn-vazio"><b>Nenhum aniversariante nesta semana</b>Os aniversários dos próximos 7 dias aparecem aqui.</div>;
  return (
    <>
      {d.itens.map((a, i) => (
        <button key={i} type="button" className="pn-item" onClick={() => onAbrir("/relatorios/cadastros/aniversariantes")}>
          <span className="avatar" style={{ width: 32, height: 32 }}>{a.nome.split(" ").map((x) => x[0]).slice(0, 2).join("")}</span>
          <span className="mid"><span className="l1">{a.nome}</span></span>
          {a.hoje ? <span className="pn-badge new">Hoje</span> : <span className="r num" style={{ fontWeight: 400, color: "var(--text-2)" }}>{a.quando}</span>}
        </button>
      ))}
    </>
  );
}

function Cadastros({ dados, onAbrir }: CorpoProps) {
  const d = dados as DadosCadastros;
  const c: [string, number | null, string][] = [["Clientes", d.clientes, "/cadastros/clientes"], ["Fornecedores", d.fornecedores, "/cadastros/fornecedores"], ["Funcionários", d.funcionarios, "/cadastros/funcionarios"]];
  return <div className="pn-cards3">{c.filter(([, n]) => n !== null).map(([k, n, r]) => <button key={k} type="button" className="pn-mini" onClick={() => onAbrir(r)}><div className="k">{k}</div><div className="n num">{n}</div><div className="k">Ver lista →</div></button>)}</div>;
}

function Atalhos({ dados }: CorpoProps) {
  const d = dados as DadosAtalhos;
  if (!d.atalhos.length) return <div className="pn-vazio"><b>Sem atalhos</b>Nenhuma ação liberada para o seu acesso.</div>;
  return <div className="pn-atalhos">{d.atalhos.map((x) => <Link key={x.id} to={apenas(x.rota)}><ArrowRight className="ic" />{x.rotulo}</Link>)}</div>;
}

const SITUACAO_META = { atingida: ["ok", "Meta atingida"], no_ritmo: ["ok", "Dentro do ritmo"], abaixo: ["warn", "Abaixo do ritmo"] } as const;

function MetasW(p: CorpoProps) {
  const d = p.dados as DadosMetas;
  if (d.linhas.length === 0) return <div className="pn-vazio"><b>Sem metas neste mês</b>Cadastre as metas em Vendas › Metas.<br /><button type="button" className="btn" onClick={() => p.onAbrir("/vendas/auxiliares?aba=metas")}>Cadastrar metas</button></div>;
  const mes = fmtMesAno(new Date(Number(d.mes.slice(0, 4)), Number(d.mes.slice(5, 7)) - 1, 1));
  return (
    <>
      <div className="pn-sub" style={{ marginTop: 0, marginBottom: 10 }}>{mes} · dia {d.diasPassados} de {d.diasMes}</div>
      {d.linhas.map((l) => {
        const [tom, texto] = SITUACAO_META[l.situacao];
        const Ic = l.situacao === "abaixo" ? Warning : CheckCircle;
        return (
          <div key={l.tipo + l.id} className="pn-meta" data-tipo={l.tipo}>
            <div className="l"><span className="nm">{l.rotulo}{l.sub && <small>{l.sub}</small>}</span><span className="num">{BRL(l.realizado)} de {BRL(l.meta)}</span></div>
            <div className="pn-meta-trilho" role="img" aria-label={`${l.rotulo}: ${fmtPct(l.pct, 0)} da meta; esperado hoje ${fmtPct(d.esperadoPct, 0)}`}>
              <i data-cresce="x" style={{ transform: `scaleX(${Math.min(1, Math.max(0, l.pct / 100))})` }} />
              <em style={{ left: `${Math.min(100, d.esperadoPct)}%` }} title="Ritmo esperado" />
            </div>
            <div className={`pn-meta-st ${tom}`}><Ic className="ic" weight="fill" />{fmtPct(l.pct, 0)} da meta · {texto}{l.situacao !== "atingida" && <> (esperado {fmtPct(d.esperadoPct, 0)})</>}</div>
            {(l.faltaPorDia != null || l.comissao != null) && (
              <div className="pn-meta-ex">
                {l.faltaPorDia != null && <span>Faltam <b className="num">{BRL(l.faltaPorDia)}</b> por dia</span>}
                {l.comissao != null && <span>Comissão do mês <b className="num">{formatar(l.comissao, "brl2")}</b></span>}
              </div>
            )}
          </div>
        );
      })}
      <div className="pn-rodape"><span>Marca escura: posição esperada hoje</span></div>
    </>
  );
}

const POR_VISUAL: Record<Visual, (p: CorpoProps) => React.ReactNode> = {
  versiculo: ({ dados }) => {
    const { titulo, subtitulo } = dados as { titulo: string; subtitulo: string };
    return <div className="pn-vazio"><b>{titulo}</b>{subtitulo} · Paráfrase</div>;
  },
  kpi: (p) => <Kpi {...p} />, serie: (p) => <Serie {...p} />, barras: (p) => <Barras {...p} />, semana: (p) => <Semana {...p} />, rosca: (p) => <RoscaW {...p} />,
  funil: (p) => <FunilW {...p} />, vencer: (p) => <Vencer {...p} />, fluxo: (p) => <FluxoW {...p} />, boletos: (p) => <Boletos {...p} />, estoque: (p) => <Estoque {...p} />,
  aniversariantes: (p) => <Aniversariantes {...p} />, agenda: (p) => <AgendaHoje {...p} />, obrigacoes: (p) => <Obrigacoes {...p} />, cadastros: (p) => <Cadastros {...p} />, atalhos: (p) => <Atalhos {...p} />, metas: (p) => <MetasW {...p} />, implantacao: (p) => <ImplantacaoCorpo dados={p.dados as DadosImplantacao} />,
};

export const Corpo = (p: CorpoProps) => {
  const v = VISUAL[p.item.tipo];
  return v ? <>{POR_VISUAL[v](p)}</> : null;
};
