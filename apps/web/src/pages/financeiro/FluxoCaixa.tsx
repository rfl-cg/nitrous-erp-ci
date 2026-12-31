import { msgErroLeitura } from "../../lib/erro";
import type { Schemas } from "@nitrous/api-client";
import { ArrowsLeftRight, FileXls, Funnel, Repeat, ShoppingBag, ShoppingCart } from "@phosphor-icons/react";
import { lazy, type ReactNode } from "react";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { plural } from "../../lib/format";
import { inteiro } from "../../lib/numeros";
import { Empty, Field, Select, Spinner } from "../../ui/ui";
import { AnelPorcento } from "../../ui/AnelPorcento";
import { dataBRd, FinTabs, periodoDoMes, mv, OQUE, PeriodoPicker, StatusSelo } from "./comum";
import { ErroApoio } from "../../ui/ErroCarregar";
import { dataCurta, fmtDiaSemana } from "../../lib/datas";
import { SelectBusca } from "../../ui/SelectBusca";
import { ABAS_FLUXO, agruparFluxoPorDia, escalaYFluxo, exportarFluxoCsv, numFluxo, pctFluxo, SEM_FILTRO_FLUXO, useFluxoCaixa, type ItemFluxo } from "./fluxoRegras";

const FluxoCaixaCelular = lazy(() => import("./celular/FluxoCaixaCelular"));

export function FluxoCaixa() {
  return <VistaPorModo celular={<FluxoCaixaCelular />} mesa={<FluxoCaixaDeMesa />} />;
}

function FluxoCaixaDeMesa() {
  const f = useFluxoCaixa({ carregarApoio: true });
  const d = f.d;

  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">Financeiro</div>
          <h1>Fluxo de caixa</h1>
        </div>
        <div className="actions">
          <button className="btn" disabled={!d} onClick={() => d && exportarFluxoCsv(d, f.aba)} data-testid="fluxo-exportar" title="Colunas do Excel: sem print">
            <FileXls className="ic" />
            Exportar
          </button>
          <PeriodoPicker valor={f.periodo} onChange={(p) => f.setPeriodo(p.de ? p : periodoDoMes())} proximo />
          <button className="icon-btn" aria-label="Busca avançada" aria-pressed={f.avancada || f.filtrando} onClick={() => f.setAvancada((v) => !v)} data-testid="fluxo-busca">
            <Funnel className="ic" />
          </button>
        </div>
      </div>
      <FinTabs />

      {f.avancada && (
        <div className="fin-busca reveal" data-testid="fluxo-busca-avancada">
          <ErroApoio
            consultas={[
              [f.contas, OQUE.contas],
              [f.centros, OQUE.centros],
              [f.plano, OQUE.plano],
            ]}
          />
          <div className="fgrid g4">
            <Field label="Loja">
              <Select
                value={f.filtros.loja}
                onChange={(e) => f.setFiltros({ ...f.filtros, loja: e.target.value })}
                options={[
                  { value: "", label: f.me.data?.loja_atual?.nome ?? "Loja atual" },
                  { value: "todas", label: "Todas as lojas" },
                ]}
                aria-label="Loja"
              />
            </Field>
            <Field label="Conta bancária">
              <Select
                value={f.filtros.conta}
                onChange={(e) => f.setFiltros({ ...f.filtros, conta: e.target.value })}
                options={(f.contas.data?.items ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))}
                placeholder="Todas"
                aria-label="Conta bancária"
              />
            </Field>
            <Field label="Centro de custo">
              <Select
                value={f.filtros.centro}
                onChange={(e) => f.setFiltros({ ...f.filtros, centro: e.target.value })}
                options={(f.centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))}
                placeholder="Todos"
                aria-label="Centro de custo"
              />
            </Field>
            <Field label="Plano de contas">
              <SelectBusca
                value={f.filtros.plano}
                onChange={(e) => f.setFiltros({ ...f.filtros, plano: e.target.value })}
                options={(f.plano.data ?? []).filter((p) => p.nivel === 3 && p.ativo).map((p) => ({ value: p.id, label: `${p.codigo} ${p.nome}` }))}
                placeholder="Todos"
                aria-label="Plano de contas"
              />
            </Field>
          </div>
          <div className="acts">
            <span className="fin-sp">campos da busca: sem print</span>
            <button className="btn" onClick={() => f.setFiltros(SEM_FILTRO_FLUXO)}>
              Limpar
            </button>
          </div>
        </div>
      )}

      <div className="fin-seg reveal" role="tablist" aria-label="Relatório" {...f.abas.lista}>
        {ABAS_FLUXO.map((a) => (
          <button key={a.value} role="tab" aria-selected={f.aba === a.value} onClick={() => f.setAba(a.value)} data-testid={`fluxo-aba-${a.value}`} {...f.abas.aba(a.value)}>
            {a.label}
          </button>
        ))}
      </div>

      {!d && f.fx.isLoading ? (
        <Spinner />
      ) : !d ? (
        <Empty title="Não foi possível montar o fluxo de caixa" text={msgErroLeitura(f.fx.error)} />
      ) : (
        <>
          <Cartoes c={d.cartoes} anterior={f.anterior} onAnterior={() => f.setAnterior((v) => !v)} />
          {f.aba === "saldo" && <AbaSaldo d={d} />}
          {f.aba === "resumo" && <AbaResumo d={d} />}
          {f.aba === "diario" && <AbaDiario d={d} />}
          {f.aba === "estatisticas" && <AbaEstatisticas d={d} />}
          {f.aba === "demonstrativo" && <AbaDemonstrativo d={d} />}
        </>
      )}
    </>
  );
}

function Cartoes({ c, anterior, onAnterior }: { c: Schemas["FluxoCartoes"]; anterior: boolean; onAnterior: () => void }) {
  const rec = c.recebimentos;
  const pag = c.pagamentos;
  const neg = (v: string) => (numFluxo(v) < 0 ? "fin-neg" : "");
  return (
    <div className="fin-cards fx-cards reveal" role="group" aria-label="Resumo do fluxo de caixa" data-testid="fluxo-cartoes">
      <button className={`fin-card ${anterior ? "on" : ""}`} onClick={onAnterior} aria-pressed={anterior} data-testid="cartao-saldo-anterior">
        <div className="tx">
          <span>Saldo anterior</span>
          <b className={`num ${anterior ? neg(c.saldo_anterior) : ""}`}>{anterior ? mv(c.saldo_anterior) : "—"}</b>
          <small>{anterior ? "incluído no saldo · clique para tirar" : "clique para incluir no saldo"}</small>
        </div>
      </button>
      <div className="fin-card" data-testid="cartao-recebimentos">
        <div className="tx">
          <span>Recebimentos</span>
          <b className="num fin-pos">{mv(rec.total)}</b>
          <small>R$ {mv(rec.quitado)} já recebidos</small>
        </div>
        <AnelPorcento pct={pctFluxo(numFluxo(rec.quitado), numFluxo(rec.total))} className="ring verde" />
      </div>
      <div className="fin-card" data-testid="cartao-pagamentos">
        <div className="tx">
          <span>Pagamentos</span>
          <b className="num fin-neg">{mv(pag.total)}</b>
          <small>R$ {mv(pag.quitado)} já pagos</small>
        </div>
        <AnelPorcento pct={pctFluxo(numFluxo(pag.quitado), numFluxo(pag.total))} className="ring vermelho" />
      </div>
      <div className="fin-card" data-testid="cartao-saldo">
        <div className="tx">
          <span>Saldo</span>
          <b className={`num ${neg(c.saldo)}`}>{mv(c.saldo)}</b>
          <small>considerando o que já foi quitado</small>
        </div>
      </div>
      <div className="fin-card" data-testid="cartao-saldo-previsto">
        <div className="tx">
          <span>Saldo previsto</span>
          <b className={`num ${neg(c.saldo_previsto)}`}>{mv(c.saldo_previsto)}</b>
          <small>incluindo valores pendentes</small>
        </div>
      </div>
    </div>
  );
}

function Origem({ l }: { l: ItemFluxo }) {
  return (
    <>
      {l.origem === "venda" && <ShoppingCart className="ic" aria-label="Originado de uma venda" />}
      {l.origem === "compra" && <ShoppingBag className="ic" aria-label="Originado de uma compra" />}
      {l.origem === "conta_fixa" && <Repeat className="ic" aria-label="Conta fixa" />}
      {l.origem === "transferencia" && <ArrowsLeftRight className="ic" aria-label="Transferência" />}
    </>
  );
}

function Linha({ l, mostrarData = true }: { l: ItemFluxo; mostrarData?: boolean }) {
  return (
    <tr className={l.tipo === "receber" ? "row-green" : "row-pink"} data-testid="fluxo-linha">
      {mostrarData && (
        <td className="num" data-label="Data">
          {dataBRd(l.vencimento)}
        </td>
      )}
      <td className="nome">
        <div className="fin-desc">
          <Origem l={l} />
          <span>
            {l.descricao}
            {l.parcelas > 1 && (
              <small>
                {" "}
                ({l.parcela}/{l.parcelas})
              </small>
            )}
            {l.entidade_nome && <small className="fx-ent">{l.entidade_nome}</small>}
          </span>
        </div>
      </td>
      <td className="muted" data-label="Plano de contas">
        {l.plano_conta_nome}
      </td>
      <td className="muted" data-label="Centro de custo">
        {l.centro_custo_nome || "—"}
      </td>
      <td className="muted" data-label="Loja">
        {l.loja_nome}
      </td>
      <td data-label="Situação">
        <StatusSelo status={l.status} />
      </td>
      <td className={`r num ${l.tipo === "receber" ? "fin-pos" : "fin-neg"}`} data-label="Valor">
        {l.tipo === "receber" ? "" : "−"}
        {mv(l.valor)}
      </td>
    </tr>
  );
}

function Cabecalho({ primeira, mostrarData = true }: { primeira: string; mostrarData?: boolean }) {
  return (
    <thead>
      <tr>
        {mostrarData && <th>Data</th>}
        <th>{primeira}</th>
        <th>Plano de contas</th>
        <th>Centro de custo</th>
        <th>Loja</th>
        <th>Situação</th>
        <th className="r">Valor</th>
      </tr>
    </thead>
  );
}

function Secao({ titulo, texto, children }: { titulo: string; texto?: ReactNode; children: ReactNode }) {
  return (
    <section className="fsec fx-sec reveal">
      <header>
        <h2>{titulo}</h2>
        {texto && <p>{texto}</p>}
      </header>
      {children}
    </section>
  );
}

function AvisoLimite({ d }: { d: Schemas["FluxoCaixa"] }) {
  return d.itens_limitado ? (
    <div className="fin-banner">
      A lista mostra os primeiros {d.itens.length} de {d.itens_total} lançamentos; os totais dos cartões incluem todos. Selecione um período menor para ver os demais.
    </div>
  ) : null;
}

function AbaSaldo({ d }: { d: Schemas["FluxoCaixa"] }) {
  const rec = d.itens.filter((l) => l.tipo === "receber");
  const pag = d.itens.filter((l) => l.tipo === "pagar");
  return (
    <>
      <AvisoLimite d={d} />
      <Secao titulo="Veja os recebimentos do período" texto={`${d.cartoes.recebimentos.quantidade} recebimentos no período, com o total na última linha`}>
        <div className="table-wrap">
          <table aria-label="Veja os recebimentos do período" className="fx-lista cartoes-cel cartoes-tab" data-testid="fluxo-recebimentos">
            <Cabecalho primeira="Recebimento" />
            <tbody>
              {rec.map((l) => (
                <Linha key={l.id} l={l} />
              ))}
              <tr className="tot tot-in">
                <td colSpan={6}>Total de recebimentos</td>
                <td className="r num fin-pos">{mv(d.cartoes.recebimentos.total)}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </Secao>
      <Secao titulo="Confira os pagamentos do período" texto={`${d.cartoes.pagamentos.quantidade} pagamentos no período, com o total na última linha`}>
        <div className="table-wrap">
          <table aria-label="Confira os pagamentos do período" className="fx-lista cartoes-cel cartoes-tab" data-testid="fluxo-pagamentos">
            <Cabecalho primeira="Pagamento" />
            <tbody>
              {pag.map((l) => (
                <Linha key={l.id} l={l} />
              ))}
              <tr className="tot tot-out">
                <td colSpan={6}>Total de pagamentos</td>
                <td className="r num fin-neg">
                  {Number(d.cartoes.pagamentos.total) ? "−" : ""}
                  {mv(d.cartoes.pagamentos.total)}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </Secao>
    </>
  );
}

function AbaResumo({ d }: { d: Schemas["FluxoCaixa"] }) {
  const c = d.cartoes;
  return (
    <>
      <Secao titulo="Compare os totais do período" texto="O que já foi quitado e o que ainda está em aberto, de cada lado">
        <div className="fx-quad" data-testid="fluxo-quad">
          <div>
            <small>Recebido</small>
            <b className="num fin-pos">{mv(c.recebimentos.quitado)}</b>
          </div>
          <div>
            <small>A receber</small>
            <b className="num">{mv(c.recebimentos.aberto)}</b>
          </div>
          <div>
            <small>Pago</small>
            <b className="num fin-neg">{mv(c.pagamentos.quitado)}</b>
          </div>
          <div>
            <small>A pagar</small>
            <b className="num">{mv(c.pagamentos.aberto)}</b>
          </div>
        </div>
      </Secao>
      <AvisoLimite d={d} />
      <Secao titulo="Acompanhe o extrato do período" texto={`${d.itens_total} ${plural(d.itens_total, "lançamento", "lançamentos")} no período, recebimentos e pagamentos juntos`}>
        <div className="table-wrap">
          <table aria-label="Acompanhe o extrato do período" className="fx-lista cartoes-cel cartoes-tab" data-testid="fluxo-extrato">
            <Cabecalho primeira="Lançamento" />
            <tbody>
              {d.itens.map((l) => (
                <Linha key={l.id} l={l} />
              ))}
            </tbody>
          </table>
        </div>
      </Secao>
    </>
  );
}

function AbaDiario({ d }: { d: Schemas["FluxoCaixa"] }) {
  const dias = d.dias;
  const W = 760;
  const H = 220;
  const pl = 58;
  const pr = 10;
  const pt = 10;
  const pb = 26;
  const valores = dias.map((x) => numFluxo(x.saldo));
  const min = Math.min(0, ...valores);
  const max = Math.max(0, ...valores);
  const x = (i: number) => pl + (dias.length <= 1 ? 0 : (i / (dias.length - 1)) * (W - pl - pr));
  const y = (v: number) => pt + (1 - (v - min) / (max - min || 1)) * (H - pt - pb);
  const linha = valores.map((v, i) => `${i ? "L" : "M"}${x(i).toFixed(1)} ${y(v).toFixed(1)}`).join(" ");
  const marcas = dias.length <= 7 ? dias.map((_, i) => i) : Array.from({ length: 7 }, (_, i) => Math.round((i * (dias.length - 1)) / 6));
  const grupos = agruparFluxoPorDia(d);
  return (
    <>
      <Secao titulo="Acompanhe o saldo dia a dia" texto="Saldo no fim de cada dia, somando os lançamentos do período">
        <div className="fx-chart">
          <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label="Saldo acumulado dia a dia no período" data-testid="fluxo-grafico-diario">
            {escalaYFluxo(min, max).map((v) => (
              <g key={v}>
                <line className="grid" x1={pl} x2={W - pr} y1={y(v)} y2={y(v)} />
                <text x={pl - 6} y={y(v) + 3} textAnchor="end">
                  {inteiro(v)}
                </text>
              </g>
            ))}
            <line className="zero" x1={pl} x2={W - pr} y1={y(0)} y2={y(0)} />
            {dias.length > 0 && <path className="area" d={`${linha} L${x(dias.length - 1)} ${y(0)} L${x(0)} ${y(0)} Z`} />}
            <path className="saldo" d={linha} />
            {marcas.map((i) => (
              <text key={i} x={x(i)} y={H - 8} textAnchor={i === dias.length - 1 && dias.length > 1 ? "end" : "middle"}>
                {dataCurta(dias[i].data)}
              </text>
            ))}
          </svg>
        </div>
      </Secao>
      <AvisoLimite d={d} />
      <Secao titulo="Confira o extrato de cada dia" texto={`${d.itens_total} ${plural(d.itens_total, "lançamento", "lançamentos")} em ${grupos.length} ${plural(grupos.length, "dia", "dias")}, com o saldo no fim de cada um`}>
        {grupos.map(({ data, itens: ls, saldoFim }) => (
          <div className="fx-dia" key={data} data-testid="fluxo-dia">
            <div className="cab">
              <span>
                {dataBRd(data)} {fmtDiaSemana(`${data}T12:00:00`)} <small>· {ls.length} lançamento{ls.length > 1 ? "s" : ""}</small>
              </span>
              <span>
                Saldo no fim do dia <b className={`num ${numFluxo(saldoFim) < 0 ? "fin-neg" : ""}`}>{mv(saldoFim)}</b>
              </span>
            </div>
            <div className="table-wrap">
              <table aria-label={`Lançamentos de ${dataBRd(data)}`} className="fx-lista cartoes-cel cartoes-tab">
                <tbody>
                  {ls.map((l) => (
                    <Linha key={l.id} l={l} mostrarData={false} />
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        ))}
      </Secao>
    </>
  );
}

function AbaEstatisticas({ d }: { d: Schemas["FluxoCaixa"] }) {
  const meses = d.meses;
  const c = d.cartoes;
  const W = 760;
  const H = 240;
  const pl = 62;
  const pr = 10;
  const pt = 12;
  const pb = 28;
  const recs = meses.map((m) => numFluxo(m.recebimentos));
  const pags = meses.map((m) => numFluxo(m.pagamentos));
  const sals = meses.map((m) => numFluxo(m.saldo));
  const media = numFluxo(d.media_mensal);
  const max = Math.max(1, ...recs, ...pags, ...sals, media);
  const min = Math.min(0, ...sals, media);
  const y = (v: number) => pt + (1 - (v - min) / (max - min || 1)) * (H - pt - pb);
  const gw = (W - pl - pr) / Math.max(1, meses.length);
  const bw = Math.min(gw * 0.3, 36);
  const cx = (i: number) => pl + gw * i + gw / 2;
  const saldoLinha = sals.map((v, i) => `${i ? "L" : "M"}${cx(i).toFixed(1)} ${y(v).toFixed(1)}`).join(" ");
  const totalEntradasSaidas = numFluxo(c.recebimentos.total) + numFluxo(c.pagamentos.total);
  const resultado = numFluxo(c.recebimentos.total) - numFluxo(c.pagamentos.total);
  const totalContas = d.contas.reduce((s, x) => s + Math.abs(numFluxo(x.valor)), 0);
  const barra = (nome: string, valor: number, total: number, classe: string, detalhe: string, negativo = false) => (
    <div key={nome}>
      <div className="topo">
        <b>{nome}</b>
        <span className={`num ${negativo ? "fin-neg" : ""}`}>
          {mv(valor)} · {pctFluxo(Math.abs(valor), total)}%
        </span>
      </div>
      <div className="trilho">
        <i className={classe} style={{ width: `${total > 0 ? (Math.abs(valor) / total) * 100 : 0}%` }} />
      </div>
      {detalhe && <small>{detalhe}</small>}
    </div>
  );
  return (
    <>
      <Secao titulo="Acompanhe o fluxo mensal" texto="Recebimentos e pagamentos de cada mês, com o saldo e a média do período">
        <div className="fx-par">
          <div>
            <small>Saldo do período</small>
            <b className={`num ${numFluxo(d.saldo_periodo) < 0 ? "fin-neg" : ""}`} data-testid="saldo-periodo">
              {mv(d.saldo_periodo)}
            </b>
          </div>
          <div>
            <small>Média mensal</small>
            <b className={`num ${media < 0 ? "fin-neg" : ""}`} data-testid="media-mensal">
              {mv(d.media_mensal)}
            </b>
          </div>
        </div>
        <div className="fx-chart">
          <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label="Recebimentos e pagamentos por mês, com saldo e média" data-testid="fluxo-grafico-mensal">
            {escalaYFluxo(min, max).map((v) => (
              <g key={v}>
                <line className="grid" x1={pl} x2={W - pr} y1={y(v)} y2={y(v)} />
                <text x={pl - 6} y={y(v) + 3} textAnchor="end">
                  {inteiro(v)}
                </text>
              </g>
            ))}
            <line className="zero" x1={pl} x2={W - pr} y1={y(0)} y2={y(0)} />
            {meses.map((m, i) => (
              <g key={m.chave}>
                <rect className="b-in" x={cx(i) - bw - 2} y={Math.min(y(recs[i]), y(0))} width={bw} height={Math.abs(y(0) - y(recs[i]))} rx="3" />
                <rect className="b-out" x={cx(i) + 2} y={Math.min(y(pags[i]), y(0))} width={bw} height={Math.abs(y(0) - y(pags[i]))} rx="3" />
                <text x={cx(i)} y={H - 9} textAnchor="middle">
                  {m.rotulo}
                </text>
              </g>
            ))}
            <path className="saldo" d={saldoLinha} />
            {sals.map((v, i) => (
              <circle key={i} className="ponto" cx={cx(i)} cy={y(v)} r="3.5" />
            ))}
            <line className="media" x1={pl} x2={W - pr} y1={y(media)} y2={y(media)} />
          </svg>
        </div>
        <div className="fx-legenda">
          <span>
            <i className="b-in" />
            Recebimentos
          </span>
          <span>
            <i className="b-out" />
            Pagamentos
          </span>
          <span>
            <i className="l-saldo" />
            Saldo
          </span>
          <span>
            <i className="l-media" />
            Média (tracejada)
          </span>
        </div>
      </Secao>
      <Secao titulo="Compare entradas e saídas" texto="Entradas, saídas e resultado do período">
        <div className="fx-barras">
          {barra("Recebimentos", numFluxo(c.recebimentos.total), totalEntradasSaidas, "in", `R$ ${mv(c.recebimentos.quitado)} recebidos · R$ ${mv(c.recebimentos.aberto)} a receber`)}
          {barra("Pagamentos", numFluxo(c.pagamentos.total), totalEntradasSaidas, "out", `R$ ${mv(c.pagamentos.quitado)} pagos · R$ ${mv(c.pagamentos.aberto)} a pagar`)}
        </div>
        <div className="fx-resultado">
          <b>Resultado do período</b>
          <span className={`num ${resultado < 0 ? "fin-neg" : ""}`} data-testid="resultado-periodo">
            {mv(resultado)}
          </span>
        </div>
      </Secao>
      <Secao titulo="Veja o movimento por conta bancária" texto="Movimentação de cada conta no período, entradas menos saídas (por vencimento) ">
        {d.contas.length === 0 ? (
          <p className="muted">Nenhum lançamento no período.</p>
        ) : (
          <div className="fx-barras" data-testid="fluxo-contas">
            {d.contas.map((x) => barra(x.nome, numFluxo(x.valor), totalContas, numFluxo(x.valor) < 0 ? "out" : "info", "", numFluxo(x.valor) < 0))}
          </div>
        )}
      </Secao>
    </>
  );
}

function AbaDemonstrativo({ d }: { d: Schemas["FluxoCaixa"] }) {
  return (
    <Secao
      titulo="Analise o demonstrativo por plano de contas"
      texto={
        <>
          Resultado de cada conta no período (por vencimento), agrupado pela classificação. Aqui se aplica o <b>plano de contas</b>, não as categorias da DRE.
        </>
      }
    >
      <div className="table-wrap">
        <table aria-label="Analise o demonstrativo por plano de contas" className="fx-dem" data-testid="fluxo-demonstrativo">
          <thead>
            <tr>
              <th>Classificação</th>
              <th>Plano de contas</th>
              <th className="r">Valor</th>
            </tr>
          </thead>
          <tbody>
            {d.demonstrativo.map((l) => (
              <tr key={l.id} className={`${l.nivel === 2 ? "mae" : "filha"} ${l.movimentacao === "pagamento" ? "row-pink" : "row-green"}`}>
                <td className="mono">{l.codigo}</td>
                <td>{l.nome}</td>
                <td className={`r num ${numFluxo(l.valor) < 0 ? "fin-neg" : ""}`}>{mv(l.valor)}</td>
              </tr>
            ))}
            <tr className="tot">
              <td colSpan={2}>Resultado do período</td>
              <td className={`r num ${numFluxo(d.demonstrativo_total) < 0 ? "fin-neg" : ""}`} data-testid="demonstrativo-total">
                {mv(d.demonstrativo_total)}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </Secao>
  );
}
