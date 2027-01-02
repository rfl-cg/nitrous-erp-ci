// Fluxo de caixa no celular (CEL-14B): desenho `fluxo.webp` — saldo previsto em destaque, gráfico legível em 360 px,
// alerta de menor saldo, resultado do período, abas de relatório acessíveis pelo teclado e listas sem rolagem lateral.
import type { Schemas } from "@nitrous/api-client";
import { Export, Funnel, Warning } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { useId } from "react";
import { capitalizar, dataCurta, fmtDiaSemana } from "../../../lib/datas";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { plural } from "../../../lib/format";
import { inteiro } from "../../../lib/numeros";
import { useCan } from "../../../lib/session";
import { EsqueletoLista } from "../../../ui/celular/Estados";
import { Folha, FolhaDeFiltros } from "../../../ui/celular/Folha";
import { Linha } from "../../../ui/celular/Linha";
import { PERIODO_INCOMPLETO, usePeriodoDaFolha } from "../../../ui/celular/PeriodoDaFolha";
import { Recolhivel } from "../../../ui/celular/Recolhivel";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { AvisoAtualizar, ErroApoio, ErroCarregar } from "../../../ui/ErroCarregar";
import { SelectBusca } from "../../../ui/SelectBusca";
import { Button, Empty, useToast } from "../../../ui/ui";
import { dataBRd, OQUE, periodoDoMes, ROTA, STATUS, type Periodo } from "../comum";
import {
  ABAS_FLUXO,
  agruparFluxoPorDia,
  escalaYFluxo,
  exportarFluxoCsv,
  menorSaldoDosDias,
  numFluxo,
  pctFluxo,
  SEM_FILTRO_FLUXO,
  useFluxoCaixa,
  type ItemFluxo,
} from "../fluxoRegras";
import { brlSinal, EstadoSemConexao14b, proporcao, tomDaCor } from "./comum-14b";
import "./fin-cel-14b.css";

export default function FluxoCaixaCelular() {
  const can = useCan();
  const nav = useNavigate();
  const toast = useToast();
  const f = useFluxoCaixa({ carregarApoio: false, carregarDiario: true });
  const [periodoAberto, setPeriodoAberto] = useEstadoDaTela("fluxo:cel:periodo", false);
  const [rascunhoPeriodo, setRascunhoPeriodo] = useEstadoDaTela<Periodo>("fluxo:cel:periodo-rascunho", () => f.periodo);
  const [detalhe, setDetalhe] = useEstadoDaTela<ItemFluxo | null>("fluxo:cel:detalhe", null);
  const [diaAberto, setDiaAberto] = useEstadoDaTela<string | null>("fluxo:cel:dia", null);
  const idLoja = useId();
  const idConta = useId();
  const idCentro = useId();
  const idPlano = useId();

  const periodoFolha = usePeriodoDaFolha(rascunhoPeriodo, setRascunhoPeriodo, "fin14");
  const periodoFiltro = usePeriodoDaFolha(f.periodo, (p) => f.setPeriodo(p.de ? p : periodoDoMes()), "fin14");

  const d = f.d;
  const semRedePausada = !d && f.fx.isPaused && !f.fx.isError;
  const menor = menorSaldoDosDias(f.dias);

  const abrirLancamento = (item: ItemFluxo) => {
    setDetalhe(null);
    const base = ROTA[item.tipo as keyof typeof ROTA];
    if (base) void nav({ to: `${base}/$id` as "/financeiro/contas-a-pagar/$id", params: { id: item.id } });
  };

  return (
    <div className="fin14-cel">
      <Tela
        nome="financeiro-fluxo"
        topo={
          <Topo
            titulo="Fluxo de caixa"
            subtitulo={f.periodo.rotulo}
            aoTocarSubtitulo={() => {
              setRascunhoPeriodo(f.periodo);
              setPeriodoAberto(true);
            }}
            aoVoltar={() => window.history.back()}
            acoes={[
              {
                rotulo: "Filtrar",
                icone: Funnel,
                selo: f.filtrosAtivos || undefined,
                abre: "dialog",
                aoTocar: () => f.setAvancada(true),
              },
              d
                ? {
                    rotulo: "Exportar",
                    icone: Export,
                    aoTocar: () => exportarFluxoCsv(d, f.aba),
                  }
                : undefined,
            ]}
          />
        }
      >
        <div className="fin14-abas" role="tablist" aria-label="Relatório" {...f.abas.lista}>
          {ABAS_FLUXO.map((a) => (
            <button key={a.value} type="button" role="tab" aria-selected={f.aba === a.value} onClick={() => f.setAba(a.value)} data-testid={`fluxo-aba-${a.value}`} {...f.abas.aba(a.value)}>
              {a.label}
            </button>
          ))}
        </div>

        <AvisoAtualizar q={f.fx} />

        {semRedePausada ? (
          <EstadoSemConexao14b aoTentar={() => void f.fx.refetch()} />
        ) : !d && f.fx.isLoading ? (
          <EsqueletoLista linhas={4} />
        ) : !d ? (
          <ErroCarregar q={f.fx} oque="o fluxo de caixa" />
        ) : (
          <>
            <CartaoPrincipalFluxo d={d} dias={f.dias} anterior={f.anterior} aoAlternarAnterior={() => f.setAnterior((v) => !v)} />

            {menor && f.dias.length > 1 && (
              <p className="fin14-alerta" data-testid="fluxo-alerta-menor-saldo">
                <Warning weight="fill" aria-hidden="true" />
                <span>
                  Menor saldo: {brlSinal(menor.valor)} em {dataBRd(menor.data)}
                </span>
              </p>
            )}

            <Secao titulo="Resultado do período">
              <div className="fin14-cartao">
                <dl className="fin14-pares">
                  <div data-testid="cartao-recebimentos">
                    <dt>Entradas</dt>
                    <dd className="fin14-pos">{brlSinal(d.cartoes.recebimentos.total)}</dd>
                  </div>
                  <div data-testid="cartao-pagamentos">
                    <dt>Saídas</dt>
                    <dd className="fin14-neg">{brlSinal(-numFluxo(d.cartoes.pagamentos.total))}</dd>
                  </div>
                  <div className="forte" data-testid="resultado-periodo">
                    <dt>Resultado</dt>
                    <dd className={numFluxo(d.cartoes.recebimentos.total) - numFluxo(d.cartoes.pagamentos.total) < 0 ? "fin14-neg" : ""}>
                      {brlSinal(numFluxo(d.cartoes.recebimentos.total) - numFluxo(d.cartoes.pagamentos.total))}
                    </dd>
                  </div>
                </dl>
                <p className="fin14-mudo">
                  Recebido: {brlSinal(d.cartoes.recebimentos.quitado)} · Pago: {brlSinal(d.cartoes.pagamentos.quitado)}
                </p>
              </div>
            </Secao>

            {d.itens_limitado && (
              <div className="fin14-banner">
                Exibindo os primeiros {d.itens.length} de {d.itens_total} lançamentos; os totais incluem o período inteiro.
              </div>
            )}

            {f.aba === "saldo" && <AbaSaldoCelular d={d} aoAbrir={setDetalhe} />}
            {f.aba === "resumo" && <AbaResumoCelular d={d} aoAbrir={setDetalhe} />}
            {f.aba === "diario" && <AbaDiarioCelular d={d} diaAberto={diaAberto} aoAlternarDia={setDiaAberto} aoAbrir={setDetalhe} />}
            {f.aba === "estatisticas" && <AbaEstatisticasCelular d={d} />}
            {f.aba === "demonstrativo" && <AbaDemonstrativoCelular d={d} />}
          </>
        )}
      </Tela>

      <FolhaDeFiltros
        aberta={periodoAberto}
        titulo="Período do fluxo de caixa"
        onFechar={() => setPeriodoAberto(false)}
        onLimpar={() => {
          const padrao = periodoDoMes();
          periodoFolha.limpar(padrao);
          setRascunhoPeriodo(padrao);
          f.setPeriodo(padrao);
          setPeriodoAberto(false);
        }}
        onAplicar={() => {
          const dig = periodoFolha.digitado();
          if (dig === null) {
            toast(PERIODO_INCOMPLETO, "erro");
            return;
          }
          const prox = dig ?? rascunhoPeriodo;
          f.setPeriodo(prox.de ? prox : periodoDoMes());
          setPeriodoAberto(false);
        }}
        rotuloAplicar="Aplicar período"
      >
        <div className="fin14-stack">{periodoFolha.bloco}</div>
      </FolhaDeFiltros>

      <FolhaDeFiltros
        aberta={f.avancada}
        titulo="Filtrar fluxo de caixa"
        onFechar={() => f.setAvancada(false)}
        onLimpar={() => {
          f.setFiltros(SEM_FILTRO_FLUXO);
          f.setPeriodo(periodoDoMes());
        }}
        onAplicar={() => {
          const dig = periodoFiltro.digitado();
          if (dig === null) {
            toast(PERIODO_INCOMPLETO, "erro");
            return;
          }
          if (dig && dig.de) f.setPeriodo(dig);
          f.setAvancada(false);
        }}
        rotuloAplicar="Aplicar filtros"
      >
        <div className="fin14-stack" data-testid="fluxo-busca-avancada">
          <ErroApoio
            consultas={[
              [f.contas, OQUE.contas],
              [f.centros, OQUE.centros],
              [f.plano, OQUE.plano],
            ]}
          />
          {periodoFiltro.bloco}
          <div className="fin14-campo">
            <label htmlFor={idLoja}>Loja</label>
            <select id={idLoja} value={f.filtros.loja} onChange={(e) => f.setFiltros({ ...f.filtros, loja: e.target.value })}>
              <option value="">{f.me.data?.loja_atual?.nome ?? "Loja atual"}</option>
              <option value="todas">Todas as lojas</option>
            </select>
          </div>
          <div className="fin14-campo">
            <label htmlFor={idConta}>Conta bancária</label>
            <select id={idConta} value={f.filtros.conta} onChange={(e) => f.setFiltros({ ...f.filtros, conta: e.target.value })}>
              <option value="">Todas</option>
              {(f.contas.data?.items ?? [])
                .filter((c) => c.ativo)
                .map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.nome}
                  </option>
                ))}
            </select>
          </div>
          <div className="fin14-campo">
            <label htmlFor={idCentro}>Centro de custo</label>
            <select id={idCentro} value={f.filtros.centro} onChange={(e) => f.setFiltros({ ...f.filtros, centro: e.target.value })}>
              <option value="">Todos</option>
              {(f.centros.data ?? [])
                .filter((c) => c.ativo)
                .map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.nome}
                  </option>
                ))}
            </select>
          </div>
          <div className="fin14-campo">
            <label htmlFor={idPlano}>Plano de contas</label>
            <SelectBusca
              id={idPlano}
              value={f.filtros.plano}
              onChange={(e) => f.setFiltros({ ...f.filtros, plano: e.target.value })}
              options={(f.plano.data ?? [])
                .filter((p) => p.nivel === 3 && p.ativo)
                .map((p) => ({ value: p.id, label: `${p.codigo} ${p.nome}` }))}
              placeholder="Todos"
            />
          </div>
        </div>
      </FolhaDeFiltros>

      <Folha
        aberta={!!detalhe}
        titulo={detalhe ? (detalhe.numero > 0 ? `Conta nº ${detalhe.numero}` : detalhe.descricao) : "Lançamento"}
        onFechar={() => setDetalhe(null)}
        rodape={
          detalhe && can(`financeiro.${detalhe.tipo}.ver`) ? (
            <Button type="button" className="cel-bt primary alto largo" onClick={() => abrirLancamento(detalhe)}>
              Abrir lançamento
            </Button>
          ) : undefined
        }
      >
        {detalhe && (
          <div className="fin14-stack">
            <div className="fin14-cartao">
              <p className="fin14-cartao-titulo">{detalhe.tipo === "receber" ? "Recebimento" : "Pagamento"}</p>
              <p className={`fin14-hero-valor ${detalhe.tipo === "receber" ? "fin14-pos" : "fin14-neg"}`}>
                {brlSinal(detalhe.tipo === "receber" ? detalhe.valor : -numFluxo(detalhe.valor))}
              </p>
              <p className="fin14-mudo">{detalhe.descricao}</p>
              <dl className="fin14-pares">
                {detalhe.entidade_nome && (
                  <div>
                    <dt>Entidade</dt>
                    <dd>{detalhe.entidade_nome}</dd>
                  </div>
                )}
                <div>
                  <dt>Vencimento</dt>
                  <dd className="fin14-num">{dataBRd(detalhe.vencimento)}</dd>
                </div>
                {detalhe.plano_conta_nome && (
                  <div>
                    <dt>Plano de contas</dt>
                    <dd>{detalhe.plano_conta_nome}</dd>
                  </div>
                )}
                {detalhe.centro_custo_nome && (
                  <div>
                    <dt>Centro de custo</dt>
                    <dd>{detalhe.centro_custo_nome}</dd>
                  </div>
                )}
                <div>
                  <dt>Loja</dt>
                  <dd>{detalhe.loja_nome}</dd>
                </div>
                <div>
                  <dt>Situação</dt>
                  <dd>{STATUS[detalhe.status]?.rotulo ?? detalhe.status}</dd>
                </div>
              </dl>
            </div>
          </div>
        )}
      </Folha>
    </div>
  );
}

function amostrarDiasComMinimo(dias: Schemas["FluxoCaixa"]["dias"]) {
  if (dias.length <= 5) return dias;
  const indices = Array.from({ length: 5 }, (_, i) => Math.round((i * (dias.length - 1)) / 4));
  let minIdx = 0;
  for (let i = 1; i < dias.length; i++) {
    if (numFluxo(dias[i].saldo) < numFluxo(dias[minIdx].saldo)) minIdx = i;
  }
  if (!indices.includes(minIdx)) {
    // Substitui o ponto intermediário mais próximo para manter o menor saldo visível e a ordem cronológica
    let alvo = 1;
    for (let k = 2; k < indices.length - 1; k++) {
      if (Math.abs(indices[k] - minIdx) < Math.abs(indices[alvo] - minIdx)) alvo = k;
    }
    indices[alvo] = minIdx;
    indices.sort((a, b) => a - b);
  }
  return indices.map((i) => dias[i]);
}

function CartaoPrincipalFluxo({
  d,
  dias,
  anterior,
  aoAlternarAnterior,
}: {
  d: Schemas["FluxoCaixa"];
  dias: Schemas["FluxoCaixa"]["dias"];
  anterior: boolean;
  aoAlternarAnterior: () => void;
}) {
  const [indiceAtivo, setIndiceAtivo] = useEstadoDaTela<number | null>("fluxo:cel:barra-ativa", null);
  // Amostra até 5 barras representativas (como no desenho `fluxo.webp`), garantindo o dia do menor saldo
  const pontos = amostrarDiasComMinimo(dias);
  const menorIdx = pontos.reduce((best, p, i) => (numFluxo(p.saldo) < numFluxo(pontos[best].saldo) ? i : best), 0);
  const maxAbs = Math.max(1, ...pontos.map((p) => Math.abs(numFluxo(p.saldo))));
  const destaqueIdx = indiceAtivo !== null && indiceAtivo < pontos.length ? indiceAtivo : menorIdx;
  const selecionado = pontos[destaqueIdx];

  return (
    <div className="fin14-cartao" data-testid="fluxo-cartoes">
      <div className="fin14-stack" style={{ gap: 2 }}>
        <p className="fin14-cartao-titulo">Saldo previsto em {dataBRd(d.ate)}</p>
        <p className={`fin14-hero-valor ${numFluxo(d.cartoes.saldo_previsto) < 0 ? "fin14-neg" : ""}`} data-testid="cartao-saldo-previsto">
          {brlSinal(d.cartoes.saldo_previsto)}
        </p>
        <p className="fin14-hero-sub" data-testid="cartao-saldo">
          Saldo atual: {brlSinal(d.cartoes.saldo)}
        </p>
      </div>

      {pontos.length > 0 && (
        <>
          <div className="fin14-grafico-barras" role="group" aria-label="Evolução do saldo no período" data-testid="fluxo-grafico-resumo">
            {pontos.map((p, i) => {
              const val = numFluxo(p.saldo);
              const alt = Math.max(12, Math.round((Math.abs(val) / maxAbs) * 80));
              return (
                <button
                  key={p.data}
                  type="button"
                  className="fin14-barra-col"
                  data-destaque={i === destaqueIdx ? "true" : undefined}
                  data-negativo={val < 0 ? "true" : undefined}
                  aria-pressed={i === destaqueIdx}
                  aria-label={`Saldo em ${dataBRd(p.data)}: ${brlSinal(val)}`}
                  onClick={() => setIndiceAtivo(i)}
                >
                  <span className="fin14-barra-trilho">
                    <span className="fin14-barra-corpo" style={{ height: `${alt}px` }} />
                  </span>
                  <span className="fin14-barra-rotulo">{dataCurta(p.data)}</span>
                </button>
              );
            })}
          </div>
          {selecionado && (
            <p className="fin14-mudo">
              Saldo em {dataBRd(selecionado.data)}: <b className="fin14-num">{brlSinal(selecionado.saldo)}</b>
            </p>
          )}
        </>
      )}

      <label className="fin14-campo-check" data-testid="cartao-saldo-anterior">
        <input type="checkbox" checked={anterior} onChange={aoAlternarAnterior} />
        <span>
          Incluir saldo anterior{anterior ? ` (${brlSinal(d.cartoes.saldo_anterior)})` : ""}
        </span>
      </label>
    </div>
  );
}

function LinhaFluxoCelular({ l, aoAbrir }: { l: ItemFluxo; aoAbrir: (l: ItemFluxo) => void }) {
  const st = STATUS[l.status] ?? { rotulo: l.status, cor: "cinza" };
  const sec = [dataBRd(l.vencimento), l.entidade_nome, l.plano_conta_nome, l.loja_nome].filter(Boolean).join(" · ");
  return (
    <Linha
      testid="fluxo-linha"
      titulo={`${l.descricao}${l.parcelas > 1 ? ` (${l.parcela}/${l.parcelas})` : ""}`}
      secundaria={sec}
      valor={brlSinal(l.tipo === "receber" ? l.valor : -numFluxo(l.valor))}
      situacao={{ texto: st.rotulo, tom: tomDaCor(st.cor) }}
      abreDialogo
      aoTocar={() => aoAbrir(l)}
    />
  );
}

function AbaSaldoCelular({ d, aoAbrir }: { d: Schemas["FluxoCaixa"]; aoAbrir: (l: ItemFluxo) => void }) {
  const rec = d.itens.filter((l) => l.tipo === "receber");
  const pag = d.itens.filter((l) => l.tipo === "pagar");
  return (
    <>
      <Secao titulo={`Recebimentos (${d.cartoes.recebimentos.quantidade})`} resumo={brlSinal(d.cartoes.recebimentos.total)}>
        {rec.length === 0 ? (
          <div className="fin14-cartao" data-testid="fluxo-recebimentos">
            <p className="fin14-mudo">Nenhum recebimento no período.</p>
          </div>
        ) : (
          <ul className="cel-cartao cel-lista" aria-label="Recebimentos do período" data-testid="fluxo-recebimentos">
            {rec.map((l) => (
              <LinhaFluxoCelular key={l.id} l={l} aoAbrir={aoAbrir} />
            ))}
          </ul>
        )}
      </Secao>
      <Secao titulo={`Pagamentos (${d.cartoes.pagamentos.quantidade})`} resumo={brlSinal(-numFluxo(d.cartoes.pagamentos.total))}>
        {pag.length === 0 ? (
          <div className="fin14-cartao" data-testid="fluxo-pagamentos">
            <p className="fin14-mudo">Nenhum pagamento no período.</p>
          </div>
        ) : (
          <ul className="cel-cartao cel-lista" aria-label="Pagamentos do período" data-testid="fluxo-pagamentos">
            {pag.map((l) => (
              <LinhaFluxoCelular key={l.id} l={l} aoAbrir={aoAbrir} />
            ))}
          </ul>
        )}
      </Secao>
    </>
  );
}

function AbaResumoCelular({ d, aoAbrir }: { d: Schemas["FluxoCaixa"]; aoAbrir: (l: ItemFluxo) => void }) {
  const c = d.cartoes;
  return (
    <>
      <div className="fin14-kpis" data-testid="fluxo-quad">
        <div className="fin14-kpi" data-tom="sucesso">
          <span>Recebido</span>
          <strong className="fin14-pos">{brlSinal(c.recebimentos.quitado)}</strong>
        </div>
        <div className="fin14-kpi">
          <span>A receber</span>
          <strong>{brlSinal(c.recebimentos.aberto)}</strong>
        </div>
        <div className="fin14-kpi" data-tom="perigo">
          <span>Pago</span>
          <strong className="fin14-neg">{brlSinal(c.pagamentos.quitado)}</strong>
        </div>
        <div className="fin14-kpi">
          <span>A pagar</span>
          <strong>{brlSinal(c.pagamentos.aberto)}</strong>
        </div>
      </div>

      <Secao titulo="Extrato do período" resumo={`${d.itens_total} ${plural(d.itens_total, "lançamento", "lançamentos")}`}>
        {d.itens.length === 0 ? (
          <Empty title="Nenhum lançamento no período" text="Altere o período ou os filtros para consultar outros lançamentos." />
        ) : (
          <ul className="cel-cartao cel-lista" aria-label="Extrato do período" data-testid="fluxo-extrato">
            {d.itens.map((l) => (
              <LinhaFluxoCelular key={l.id} l={l} aoAbrir={aoAbrir} />
            ))}
          </ul>
        )}
      </Secao>
    </>
  );
}

function AbaDiarioCelular({
  d,
  diaAberto,
  aoAlternarDia,
  aoAbrir,
}: {
  d: Schemas["FluxoCaixa"];
  diaAberto: string | null;
  aoAlternarDia: (dia: string | null) => void;
  aoAbrir: (l: ItemFluxo) => void;
}) {
  const dias = d.dias;
  const W = 340;
  const H = 170;
  const pl = 48;
  const pr = 10;
  const pt = 12;
  const pb = 26;
  const valores = dias.map((x) => numFluxo(x.saldo));
  const min = Math.min(0, ...valores);
  const max = Math.max(0, ...valores);
  const x = (i: number) => pl + (dias.length <= 1 ? 0 : (i / (dias.length - 1)) * (W - pl - pr));
  const y = (v: number) => pt + (1 - (v - min) / (max - min || 1)) * (H - pt - pb);
  const linha = valores.map((v, i) => `${i ? "L" : "M"}${x(i).toFixed(1)} ${y(v).toFixed(1)}`).join(" ");
  const marcas = dias.length <= 4 ? dias.map((_, i) => i) : Array.from({ length: 4 }, (_, i) => Math.round((i * (dias.length - 1)) / 3));
  const grupos = agruparFluxoPorDia(d);

  return (
    <>
      {dias.length > 0 && (
        <Secao titulo="Saldo dia a dia">
          <div className="fin14-cartao">
            <div className="fin14-svg-wrap">
              <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label="Saldo acumulado dia a dia no período" data-testid="fluxo-grafico-diario">
                {escalaYFluxo(min, max, 3).map((v) => (
                  <g key={v}>
                    <line className="grid" x1={pl} x2={W - pr} y1={y(v)} y2={y(v)} />
                    <text x={pl - 6} y={y(v) + 4} textAnchor="end">
                      {inteiro(v)}
                    </text>
                  </g>
                ))}
                <line className="zero" x1={pl} x2={W - pr} y1={y(0)} y2={y(0)} />
                <path className="area" d={`${linha} L${x(dias.length - 1)} ${y(0)} L${x(0)} ${y(0)} Z`} />
                <path className="saldo" d={linha} />
                {marcas.map((i) => (
                  <text key={i} x={x(i)} y={H - 6} textAnchor={i === dias.length - 1 && dias.length > 1 ? "end" : i === 0 ? "start" : "middle"}>
                    {dataCurta(dias[i].data)}
                  </text>
                ))}
              </svg>
            </div>
          </div>
        </Secao>
      )}

      <Secao titulo="Movimento por dia" resumo={`${grupos.length} ${plural(grupos.length, "dia", "dias")}`}>
        {grupos.length === 0 ? (
          <Empty title="Nenhum lançamento no período" text="Altere o período para consultar o movimento diário." />
        ) : (
          <div className="fin14-stack">
            {grupos.map(({ data, itens: ls, liquido, saldoFim }) => {
              const tituloDia = `${capitalizar(fmtDiaSemana(`${data}T12:00:00`))}, ${dataBRd(data)}`;
              const resumoDia = ls.length === 1 ? ls[0].descricao : `${ls.length} lançamentos · saldo ${brlSinal(saldoFim)}`;
              return (
                <div key={data} data-testid="fluxo-dia">
                  <Recolhivel
                    titulo={`${tituloDia} · ${brlSinal(liquido)}`}
                    classe="fin14-rec"
                    aberta={diaAberto === data}
                    aoAlternar={(ab) => aoAlternarDia(ab ? data : null)}
                  >
                    <div className="fin14-stack">
                      <p className="fin14-mudo">
                        {resumoDia} · Saldo no fim do dia: <b className={`fin14-num ${numFluxo(saldoFim) < 0 ? "fin14-neg" : ""}`}>{brlSinal(saldoFim)}</b>
                      </p>
                      <ul className="cel-cartao cel-lista" aria-label={`Lançamentos de ${dataBRd(data)}`}>
                        {ls.map((l) => (
                          <LinhaFluxoCelular key={l.id} l={l} aoAbrir={aoAbrir} />
                        ))}
                      </ul>
                    </div>
                  </Recolhivel>
                </div>
              );
            })}
          </div>
        )}
      </Secao>
    </>
  );
}

function AbaEstatisticasCelular({ d }: { d: Schemas["FluxoCaixa"] }) {
  const meses = d.meses;
  const c = d.cartoes;
  const W = 340;
  const H = 190;
  const pl = 48;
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
  const bw = Math.min(gw * 0.3, 24);
  const cx = (i: number) => pl + gw * i + gw / 2;
  const saldoLinha = sals.map((v, i) => `${i ? "L" : "M"}${cx(i).toFixed(1)} ${y(v).toFixed(1)}`).join(" ");
  const totalES = numFluxo(c.recebimentos.total) + numFluxo(c.pagamentos.total);
  const totalContas = d.contas.reduce((s, x) => s + Math.abs(numFluxo(x.valor)), 0);
  const passoRotulo = meses.length > 5 ? Math.ceil(meses.length / 4) : 1;

  return (
    <>
      <div className="fin14-kpis">
        <div className="fin14-kpi">
          <span>Saldo do período</span>
          <strong className={numFluxo(d.saldo_periodo) < 0 ? "fin14-neg" : ""} data-testid="saldo-periodo">
            {brlSinal(d.saldo_periodo)}
          </strong>
        </div>
        <div className="fin14-kpi">
          <span>Média mensal</span>
          <strong className={media < 0 ? "fin14-neg" : ""} data-testid="media-mensal">
            {brlSinal(d.media_mensal)}
          </strong>
        </div>
      </div>

      {meses.length > 0 && (
        <Secao titulo="Fluxo mensal">
          <div className="fin14-cartao">
            <div className="fin14-svg-wrap">
              <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label="Recebimentos e pagamentos por mês, com saldo e média" data-testid="fluxo-grafico-mensal">
                {escalaYFluxo(min, max, 3).map((v) => (
                  <g key={v}>
                    <line className="grid" x1={pl} x2={W - pr} y1={y(v)} y2={y(v)} />
                    <text x={pl - 6} y={y(v) + 4} textAnchor="end">
                      {inteiro(v)}
                    </text>
                  </g>
                ))}
                <line className="zero" x1={pl} x2={W - pr} y1={y(0)} y2={y(0)} />
                {meses.map((m, i) => (
                  <g key={m.chave}>
                    <rect className="b-in" x={cx(i) - bw - 1.5} y={Math.min(y(recs[i]), y(0))} width={bw} height={Math.abs(y(0) - y(recs[i]))} rx="3" />
                    <rect className="b-out" x={cx(i) + 1.5} y={Math.min(y(pags[i]), y(0))} width={bw} height={Math.abs(y(0) - y(pags[i]))} rx="3" />
                    {(i % passoRotulo === 0 || i === meses.length - 1) && (
                      <text x={cx(i)} y={H - 8} textAnchor="middle">
                        {m.rotulo.slice(0, 3)}
                      </text>
                    )}
                  </g>
                ))}
                <path className="saldo" d={saldoLinha} />
                {sals.map((v, i) => (
                  <circle key={i} className="ponto" cx={cx(i)} cy={y(v)} r="3" />
                ))}
                <line className="media" x1={pl} x2={W - pr} y1={y(media)} y2={y(media)} />
              </svg>
            </div>
            <div className="fin14-legenda">
              <span>
                <i className="in" />
                Recebimentos
              </span>
              <span>
                <i className="out" />
                Pagamentos
              </span>
              <span>
                <i className="saldo" />
                Saldo
              </span>
              <span>
                <i className="media" />
                Média
              </span>
            </div>
          </div>
        </Secao>
      )}

      <Secao titulo="Entradas e saídas">
        <ul className="cel-cartao fin14-prog-lista">
          <li className="fin14-prog-item">
            <div className="fin14-prog-topo">
              <span className="fin14-prog-nome">Recebimentos</span>
              <span className="fin14-prog-val fin14-pos">{brlSinal(c.recebimentos.total)}</span>
            </div>
            <div className="fin14-prog-linha">
              <span className="fin14-trilho">
                <i className="in" style={{ ["--p" as string]: proporcao(numFluxo(c.recebimentos.total), totalES) }} />
              </span>
              <span className="fin14-prog-pct">{pctFluxo(numFluxo(c.recebimentos.total), totalES)} %</span>
            </div>
            <span className="fin14-mudo">
              {brlSinal(c.recebimentos.quitado)} recebidos · {brlSinal(c.recebimentos.aberto)} a receber
            </span>
          </li>
          <li className="fin14-prog-item">
            <div className="fin14-prog-topo">
              <span className="fin14-prog-nome">Pagamentos</span>
              <span className="fin14-prog-val fin14-neg">{brlSinal(c.pagamentos.total)}</span>
            </div>
            <div className="fin14-prog-linha">
              <span className="fin14-trilho">
                <i className="out" style={{ ["--p" as string]: proporcao(numFluxo(c.pagamentos.total), totalES) }} />
              </span>
              <span className="fin14-prog-pct">{pctFluxo(numFluxo(c.pagamentos.total), totalES)} %</span>
            </div>
            <span className="fin14-mudo">
              {brlSinal(c.pagamentos.quitado)} pagos · {brlSinal(c.pagamentos.aberto)} a pagar
            </span>
          </li>
        </ul>
      </Secao>

      <Secao titulo="Movimento por conta bancária">
        {d.contas.length === 0 ? (
          <div className="fin14-cartao" data-testid="fluxo-contas">
            <p className="fin14-mudo">Nenhum lançamento no período.</p>
          </div>
        ) : (
          <ul className="cel-cartao fin14-prog-lista" data-testid="fluxo-contas">
            {d.contas.map((x) => {
              const v = numFluxo(x.valor);
              return (
                <li key={x.nome} className="fin14-prog-item">
                  <div className="fin14-prog-topo">
                    <span className="fin14-prog-nome">{x.nome}</span>
                    <span className={`fin14-prog-val ${v < 0 ? "fin14-neg" : ""}`}>{brlSinal(v)}</span>
                  </div>
                  <div className="fin14-prog-linha">
                    <span className="fin14-trilho">
                      <i className={v < 0 ? "out" : "info"} style={{ ["--p" as string]: proporcao(v, totalContas) }} />
                    </span>
                    <span className="fin14-prog-pct">{pctFluxo(Math.abs(v), totalContas)} %</span>
                  </div>
                </li>
              );
            })}
          </ul>
        )}
      </Secao>
    </>
  );
}

function AbaDemonstrativoCelular({ d }: { d: Schemas["FluxoCaixa"] }) {
  return (
    <Secao titulo="Demonstrativo por plano de contas" resumo={brlSinal(d.demonstrativo_total)}>
      <ul className="cel-cartao fin14-dre-lista" aria-label="Demonstrativo por plano de contas" data-testid="fluxo-demonstrativo">
        {d.demonstrativo.map((l) => {
          const val = numFluxo(l.valor);
          return (
            <li key={l.id} className="fin14-dre-item">
              <div className={`fin14-dre-linha ${l.nivel === 2 ? "totalizador" : "filha"}`}>
                <div className="fin14-dre-corpo">
                  <span className="fin14-dre-nome">
                    <span className="fin14-mudo">{l.codigo}</span> {l.nome}
                  </span>
                  <span className={`fin14-dre-val ${val < 0 ? "fin14-neg" : ""}`}>{brlSinal(val)}</span>
                </div>
              </div>
            </li>
          );
        })}
        <li className="fin14-dre-item">
          <div className="fin14-dre-linha totalizador">
            <div className="fin14-dre-corpo">
              <span className="fin14-dre-nome">Resultado do período</span>
              <span className={`fin14-dre-val ${numFluxo(d.demonstrativo_total) < 0 ? "fin14-neg" : ""}`} data-testid="demonstrativo-total">
                {brlSinal(d.demonstrativo_total)}
              </span>
            </div>
          </div>
        </li>
      </ul>
    </Secao>
  );
}
