import { ehProblema } from "@nitrous/api-client";
import { CalendarBlank, CalendarCheck, CaretDown, CaretUp, FileXls, Funnel, MagnifyingGlass, Megaphone, Printer, Rows, UsersThree } from "@phosphor-icons/react";
import { Link, useParams } from "@tanstack/react-router";
import { lazy, useState, type ReactNode } from "react";
import { fmtDataHoraSeg } from "../../lib/datas";
import { msgErroLeitura } from "../../lib/erro";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { brl } from "../../lib/format";
import { numeroAte } from "../../lib/numeros";
import { AnelPorcento } from "../../ui/AnelPorcento";
import { ColunasMenu } from "../../ui/ColunasMenu";
import { ErroCarregar, ErroOpcoes, opcoesFalharam } from "../../ui/ErroCarregar";
import { CelulaProduto } from "../../ui/LinhaProduto";
import { BotoesPagina } from "../../ui/Paginacao";
import { SelectBusca } from "../../ui/SelectBusca";
import { Empty, Field, Input, Popover, Select, Spinner, Tabs, ThOrdenavel } from "../../ui/ui";
import { AgingGrafico, AgingRanking } from "./Aging";
import { AgendarEnvio } from "./AgendarEnvio";
import { CarteiraRisco } from "./CarteiraRisco";
import { ClientesInativos } from "./ClientesInativos";
import { nomeGrupo, useCatalogo, type RelatorioInfo } from "./comum";
import { CustosCompras } from "./CustosCompras";
import { Pareto } from "./Pareto";
import { semRede, SemRede } from "./SemRede";
import { Celula, GerarAjusteIntegridade, INTEGRIDADE_OCULTAS, negativoVermelho, useRelatorio, valorCartao } from "./relatorioRegras";

const RelatorioCelular = lazy(() => import("./celular/RelatorioCelular"));

export function RelatorioTela() {
  const { id } = useParams({ strict: false }) as { grupo: string; id: string };
  const cat = useCatalogo();
  if (cat.isLoading) return <Spinner />;
  if (semRede(cat)) return <div className="rel-raiz"><SemRede q={cat} /></div>;
  const info = cat.data?.find((r) => r.id === id);
  const raiz = (el: ReactNode) => <div className="rel-raiz">{el}</div>;
  if (!info && opcoesFalharam(cat)) return raiz(<ErroCarregar q={cat} oque="o relatório" />);
  if (!info) {
    return raiz(<Empty icon={<MagnifyingGlass className="ic" />} title="Relatório não encontrado" text="Ele não existe ou você não tem permissão para vê-lo." action={<Link to="/relatorios" className="btn">Todos os relatórios</Link>} />);
  }
  if (info.id === "carteira-em-risco") return raiz(<CarteiraRisco />);
  if (info.id === "custo-que-subiu" || info.id === "custo-defasado") return raiz(<CustosCompras key={info.id} modo={info.id === "custo-que-subiu" ? "subiu" : "defasado"} />);
  if (info.id === "clientes-inativos") return raiz(<ClientesInativos />);
  return <VistaPorModo key={info.id} celular={<RelatorioCelular info={info} />} mesa={<RelatorioCorpoMesa info={info} />} />;
}

function RelatorioCorpoMesa({ info }: { info: RelatorioInfo }) {
  const s = useRelatorio(info);
  const r = s.r;
  const bloco = s.bloco;
  const extra = s.extra;
  const pagamentos = r?.pagamentos;

  const botaoImprimir = (
    <button className="btn" onClick={s.imprimir} disabled={!r || ((bloco?.linhas.length ?? 0) === 0 && r.grupos.length === 0 && r.cartoes.length === 0)} data-testid="rel-imprimir">
      <Printer className="ic" />
      Imprimir
    </button>
  );

  const campo = (f: RelatorioInfo["filtros"][number]) => {
    const v = s.rascunho[f.id] ?? "";
    const set = (x: string) => s.setRascunho({ ...s.rascunho, [f.id]: x });
    if (f.id === "loja_id") {
      return <Select value={v} onChange={(e) => set(e.target.value)} placeholder={s.me.data?.loja_atual?.nome ?? "Loja atual"} options={[{ value: "todas", label: "Todas as lojas" }, ...(s.me.data?.lojas ?? []).map((l) => ({ value: l.id, label: l.nome }))]} aria-label={f.rotulo} />;
    }
    if (s.fontes.data && f.id in s.fontes.data.opcoes) return <Select value={v} onChange={(e) => set(e.target.value)} placeholder="Todos" options={s.fontes.data.opcoes[f.id]} aria-label={f.rotulo} data-testid={`filtro-${f.id}`} />;
    if (f.tipo === "escolha") return <Select value={v} onChange={(e) => set(e.target.value)} placeholder="Todos" options={(f.opcoes ?? []).map((o) => ({ value: o.valor, label: o.rotulo }))} aria-label={f.rotulo} data-testid={`filtro-${f.id}`} />;
    if (f.tipo === "vendedor" || f.id === "vendedor_id") return <SelectBusca value={v} onChange={(e) => set(e.target.value)} placeholder="Todos" options={(s.vendedores.data?.items ?? []).map((x) => ({ value: x.id, label: x.nome }))} aria-label={f.rotulo} data-testid={`filtro-${f.id}`} />;
    return <Input type={f.tipo === "data" ? "date" : "text"} value={v} onChange={(e) => set(e.target.value)} onKeyDown={(e) => e.key === "Enter" && s.gerar()} aria-label={f.rotulo} data-testid={`filtro-${f.id}`} />;
  };

  return (
    <div className="rel-raiz">
      {s.exportacaoNode}
      {s.marca(r?.impressao_controlada)}
      <AgendarEnvio
        aberto={s.agendando}
        onFechar={() => s.setAgendando(false)}
        nomeSugerido={info.titulo}
        origem={{ tipo: "relatorio", relatorioId: info.id, filtros: Object.fromEntries(Object.entries(s.filtros).filter(([, v]) => v)), colunas: s.colunas, sort: s.sort.campo, ordem: s.sort.ordem, temPeriodo: s.temPeriodo }}
      />
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            {info.grupo === "logs" ? <Link to="/configuracoes">Configurações</Link> : <Link to="/relatorios">Relatórios</Link>} · <Link to="/relatorios/$grupo" params={{ grupo: info.grupo }}>{nomeGrupo(info.grupo)}</Link>
          </div>
          <h1>{info.titulo}</h1>
        </div>
      </div>

      <div className="rel-print-cab">
        <b>{info.titulo}</b>
        {s.me.data?.loja_atual?.nome} · gerado em {fmtDataHoraSeg(new Date())}
        {s.aplicados.length > 0 && <div>Filtros: {s.aplicados.join(" · ")}</div>}
      </div>

      <div className="toolbar reveal rel-noprint">
        {info.id === "contas-bancarias" && r?.impressao_controlada && botaoImprimir}
        {info.id !== "contas-bancarias" && (
          <>
            <ColunasMenu
              colunas={info.colunas.filter((c) => !(info.id === "integridade-estoque" && INTEGRIDADE_OCULTAS.includes(c.id))).map((c) => ({ id: c.id, rotulo: c.titulo }))}
              visiveis={s.colunas}
              aoAlternar={(id) => s.alternar(id)}
              cabecalho="Selecione o que aparece na tela, na impressão e no arquivo."
              rotulo="Gerenciar colunas"
              variante="botao"
              testId="rel-colunas"
              moldura={{ className: "rel-colunas", testId: "rel-colunas-painel" }}
              linha={{ className: null }}
              alinhar="left"
              testIdColuna={(id) => `coluna-${id}`}
            />
            {botaoImprimir}
            <Popover
              trigger={({ toggle, ref, open }) => (
                <button ref={ref} className="btn" onClick={toggle} aria-expanded={open} disabled={s.baixando || ((!r || r.total === 0) && !ehProblema(s.rel.error, "aprovacao_necessaria"))} data-testid="rel-exportar">
                  <FileXls className="ic" />
                  Exportar
                </button>
              )}
            >
              {(close) => (
                <>
                  <button className="it rel-it" onClick={() => (close(), s.exportar("xlsx"))} data-testid="rel-exportar-xlsx">
                    <FileXls className="ic" />
                    Planilha (.xlsx)
                  </button>
                  <button className="it rel-it" onClick={() => (close(), s.exportar("csv"))} data-testid="rel-exportar-csv">
                    <FileXls className="ic" />
                    CSV
                  </button>
                </>
              )}
            </Popover>
            <button className="btn" onClick={() => s.setAgendando(true)} data-testid="rel-agendar">
              <CalendarCheck className="ic" />
              Agendar envio
            </button>
            {info.id === "estoque-parado" && s.can("marketing.promocoes.editar") && (
              <Link to="/marketing/promocoes" className="btn" data-testid="rel-fazer-promocao">
                <Megaphone className="ic" />
                Fazer promoção
              </Link>
            )}
          </>
        )}
        {info.filtros.find((f) => f.id === "agrupar")?.opcoes?.some((o) => o.valor === "venda") && (
          <button
            className="btn"
            onClick={() => s.agrupar(s.filtros.agrupar === "venda" ? "cliente" : "venda")}
            title={s.filtros.agrupar === "venda" ? "Agrupado por venda. Clique para agrupar por cliente." : "Agrupado por cliente. Clique para agrupar por venda."}
            data-testid="rel-agrupar"
          >
            {s.filtros.agrupar === "venda" ? <Rows className="ic" /> : <UsersThree className="ic" />}
            {s.filtros.agrupar === "venda" ? "Por venda" : "Por cliente"}
          </button>
        )}
        <div className="rel-dir">
          {s.temPeriodo && (
            <Popover
              align="right"
              trigger={({ toggle, ref, open }) => (
                <button ref={ref} className="btn" onClick={toggle} aria-expanded={open} data-testid="rel-periodo">
                  <CalendarBlank className="ic" />
                  {s.periodoAtual}
                </button>
              )}
            >
              {(close) => (
                <>
                  {s.atalhos.map((a) => (
                    <button key={a.rotulo} className="it rel-it" onClick={() => (s.periodo(a), close())}>
                      {a.rotulo}
                    </button>
                  ))}
                  <button className="it rel-it" onClick={() => (s.setAvancada(true), close())}>
                    Selecione o período
                  </button>
                </>
              )}
            </Popover>
          )}
          <button className="btn" aria-pressed={s.avancada} onClick={() => s.setAvancada((v) => !v)} data-testid="rel-busca">
            <Funnel className="ic" />
            Busca avançada
          </button>
        </div>
      </div>

      {s.avancada && (
        <div className="rel-busca reveal rel-noprint" data-testid="rel-busca-painel">
          <p>Preencha apenas os filtros desejados e clique em Gerar.</p>
          <div className="fgrid">
            {info.filtros.map((f) => (
              <Field key={f.id} label={f.rotulo}>
                {campo(f)}
              </Field>
            ))}
          </div>
          <ErroOpcoes q={s.vendedores} oque="os vendedores" />
          <ErroOpcoes q={s.opcoesDasFontes} oque="as opções dos filtros" />
          <div className="acts">
            <button className="btn" onClick={s.limpar} data-testid="rel-limpar">
              Limpar
            </button>
            <button className="btn primary" onClick={s.gerar} data-testid="rel-gerar">
              Gerar
            </button>
          </div>
        </div>
      )}

      {!s.gerado ? (
        <Empty icon={<Funnel className="ic" />} title="Selecione os filtros e clique em Gerar" text="Abra a Busca avançada para preencher os filtros deste relatório." action={<button className="btn primary" onClick={() => s.setAvancada(true)}>Busca avançada</button>} />
      ) : s.rel.isError ? (
        <p role="alert">{msgErroLeitura(s.rel.error, "Não foi possível gerar o relatório.")}</p>
      ) : s.rel.isLoading || !r || !bloco ? (
        <Spinner />
      ) : (
        <div className="reveal">
          {r.cartoes.length > 0 && (
            <div className="rel-cartoes" data-testid="rel-cartoes">
              {r.cartoes.map((c) => (
                <div key={c.rotulo} className={c.percentual ? "com-anel" : undefined}>
                  <div>
                    <small>{c.rotulo}</small>
                    <b className={["num", c.tipo === "dinheiro" ? negativoVermelho(c.valor, info.grupo === "financeiro") : undefined].filter(Boolean).join(" ")}>{valorCartao(c)}</b>
                    {c.detalhe && <span>{c.detalhe}</span>}
                  </div>
                  {c.percentual && <AnelPorcento pct={Number(c.percentual)} className="rel-anel" testid="rel-anel" />}
                </div>
              ))}
            </div>
          )}
          {r.aviso && <p className="rel-aviso" role="status" data-testid="rel-aviso">{r.aviso}</p>}
          {pagamentos && pagamentos.length > 0 && <><h2>Formas de pagamento</h2><div className="rel-cartoes">{pagamentos.map((p, i) => <div key={i}><small>{p.rotulo}</small><b>{brl(p.valor)}</b></div>)}</div></>}
          {r?.impostos && r.impostos.length > 0 && <><h2>Impostos</h2><small className="rel-nota">Soma dos impostos destacados nas notas do período</small><div className="rel-cartoes" data-testid="rel-impostos">{r.impostos.map((p, i) => <div key={i}><small>{p.rotulo}</small><b>{brl(p.valor)}</b></div>)}</div></>}
          {info.id === "vendas" && <h2>Vendas do período</h2>}
          {info.id.startsWith("aging-a-") && s.abas.length === 3 && <AgingGrafico lado={info.id === "aging-a-pagar" ? "pagar" : "receber"} faixas={s.abas[1]} ranking={s.abas[2]} />}
          {s.abas.length > 1 && s.filtros.detalhado !== "nao" && (
            <div className="rel-noprint" data-testid="rel-abas">
              <Tabs items={s.abas.map((b, i) => ({ value: String(i), label: b.titulo }))} value={String(s.aba)} onChange={(v) => s.setAba(Number(v))} />
            </div>
          )}
          {r.grafico && (
            <div className="rel-noprint" data-testid="rel-vistas">
              <Tabs items={[{ value: "tabela", label: "Tabela" }, { value: "grafico", label: "Gráfico" }]} value={s.vista} onChange={(v) => s.setVista(v as "tabela" | "grafico")} />
            </div>
          )}
          {r.grafico && s.vista === "grafico" ? (
            <Pareto g={r.grafico} />
          ) : info.id === "contas-bancarias" ? <GraficoContas linhas={bloco.linhas} /> : s.filtros.detalhado === "nao" ? null : extra && info.id.startsWith("aging-a-") && s.aba === 2 ? (
            <AgingRanking lado={info.id === "aging-a-pagar" ? "pagar" : "receber"} bloco={extra} />
          ) : extra ? (
            <div className="table-wrap">
              <table aria-label={extra.titulo} className="rel-tabela" data-testid="rel-tabela-extra">
                <thead>
                  <tr>
                    {extra.colunas.map((c) => (
                      <th key={c.id} className={c.tipo === "dinheiro" || c.tipo === "numero" ? "r" : ""}>
                        {c.titulo}
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {extra.linhas.map((l, i) => (
                    <tr key={i}>
                      {extra.colunas.map((c, j) => (
                        <td key={c.id} data-label={c.titulo} className={c.tipo === "dinheiro" || c.tipo === "numero" ? "r num" : ""}>
                          <Celula col={c} v={l[j]} vermelho={info.grupo === "financeiro"} />
                        </td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          ) : r.total === 0 ? (
            <Empty icon={<MagnifyingGlass className="ic" />} title="Nenhum resultado para estes filtros" text="Altere o período ou ajuste os filtros da busca avançada." action={<button className="btn" onClick={s.limpar}>Limpar busca</button>} />
          ) : (
            <>
              <div className="rel-bloco-h">
                <span data-testid="rel-total">{r.grupos.length > 0 ? (r.total === 1 ? "1 grupo" : `${numeroAte(r.total, 3)} grupos`) : r.total === 1 ? "1 resultado" : `${numeroAte(r.total, 3)} resultados`}</span>
                <span className="rel-noprint rel-opcoes">
                  {r.grupos.length === 0 && (
                    <label className="rel-so-mobile">
                      Ordenar por{" "}
                      <select value={s.sort.campo} onChange={(e) => (s.setSort({ campo: e.target.value, ordem: "asc" }), s.setPage(1))} aria-label="Ordenar por" data-testid="rel-ordenar">
                        {s.colunasEscolhidas.filter((c) => c.ordenavel).map((c) => (
                          <option key={c.id} value={c.id}>
                            {c.titulo}
                          </option>
                        ))}
                      </select>
                      <button className="btn" onClick={() => s.setSort((x) => ({ ...x, ordem: x.ordem === "asc" ? "desc" : "asc" }))} aria-label={s.sort.ordem === "asc" ? "Ordem crescente" : "Ordem decrescente"}>
                        {s.sort.ordem === "asc" ? <CaretUp className="ic" /> : <CaretDown className="ic" />}
                      </button>
                    </label>
                  )}
                  {r.grupos.length > 0 && (
                    <button className="btn" onClick={() => s.setAbertos(s.abertos.size === r.grupos.length ? new Set() : new Set(r.grupos.map((_, i) => i)))} data-testid="rel-expandir">
                      {s.abertos.size === r.grupos.length ? "Recolher tudo" : "Expandir tudo"}
                    </button>
                  )}
                  <label>
                    Por página{" "}
                    <select value={s.perPage} onChange={(e) => (s.setPerPage(Number(e.target.value)), s.setPage(1))} aria-label="Por página" data-testid="rel-por-pagina">
                      {[25, 50, 100, 500].map((n) => (
                        <option key={n} value={n}>
                          {n}
                        </option>
                      ))}
                    </select>
                  </label>
                </span>
              </div>
              {r.grupos.length > 0 ? (
                <div className="rel-grupos" data-testid="rel-grupos">
                  {r.grupos.map((g, i) => (
                    <details
                      key={`${g.titulo}-${i}`}
                      className="rel-grupo-item"
                      open={s.abertos.has(i)}
                      onToggle={(e) => {
                        const aberto = (e.currentTarget as HTMLDetailsElement).open;
                        s.setAbertos((a) => {
                          if (a.has(i) === aberto) return a;
                          const n = new Set(a);
                          if (aberto) n.add(i);
                          else n.delete(i);
                          return n;
                        });
                      }}
                      data-testid="rel-grupo"
                    >
                      <summary>
                        <span className="tit">
                          <b>{g.titulo}</b>
                          {g.subtitulo && <small>{g.subtitulo}</small>}
                        </span>
                        <span className="res num">
                          {g.itens} {g.itens === 1 ? "item" : "itens"} · {g.quantidade} un · {brl(g.total)}
                        </span>
                      </summary>
                      <div className="table-wrap">
                        <table aria-label={`${info.titulo}: ${g.titulo}`} className="rel-tabela">
                          <thead>
                            <tr>
                              {s.colunasEscolhidas.map((c) => (
                                <th key={c.id} className={c.tipo === "dinheiro" || c.tipo === "numero" ? "r" : ""}>
                                  {c.titulo}
                                </th>
                              ))}
                            </tr>
                          </thead>
                          <tbody>
                            {g.linhas.map((l, k) => (
                              <tr key={k}>
                                {s.colunasEscolhidas.map((c, j) => (
                                  <td key={c.id} data-label={c.titulo} className={c.tipo === "dinheiro" || c.tipo === "numero" ? "r num" : ""}>
                                    {c.id === bloco.coluna_produto ? <CelulaProduto foto={g.fotos?.[k] || null}><Celula col={c} v={l[j]} /></CelulaProduto> : <Celula col={c} v={l[j]} vermelho={info.grupo === "financeiro"} />}
                                  </td>
                                ))}
                              </tr>
                            ))}
                          </tbody>
                        </table>
                      </div>
                    </details>
                  ))}
                </div>
              ) : (
                <div className="table-wrap">
                  <table aria-label={info.titulo} className="rel-tabela" data-testid="rel-tabela">
                    <thead>
                      <tr>
                        {s.colunasEscolhidas.map((c) => (
                          <ThOrdenavel key={c.id} className={c.tipo === "dinheiro" || c.tipo === "numero" ? "r" : ""} ordenavel={!!c.ordenavel} ordem={s.sort.campo === c.id ? s.sort.ordem : null} onOrdenar={() => s.ordenar(c)}>{c.titulo}</ThOrdenavel>
                        ))}
                        {info.id === "integridade-estoque" && <th className="rel-noprint">Ação</th>}
                      </tr>
                    </thead>
                    <tbody>
                      {bloco.linhas.filter((l) => info.id !== "plano-de-contas" || ![...s.recolhidas].some((c) => l[s.colunasEscolhidas.findIndex((x) => x.id === "classificacao")]?.startsWith(c + "."))).map((l, i) => (
                        <tr key={i}>
                          {s.colunasEscolhidas.map((c, j) => (
                            <td key={c.id} data-label={c.titulo} className={c.tipo === "dinheiro" || c.tipo === "numero" ? "r num" : ""}>
                              {info.id === "plano-de-contas" && c.id === "plano" && s.colunasEscolhidas.some((x) => x.id === "classificacao") ? (() => {
                                const codigo = l[s.colunasEscolhidas.findIndex((x) => x.id === "classificacao")];
                                const grupo = bloco.grupos_recolhiveis?.includes(codigo);
                                return grupo ? <button className="btn rel-arvore" style={{ minHeight: 44 }} aria-expanded={!s.recolhidas.has(codigo)} onClick={() => s.setRecolhidas((old) => { const next = new Set(old); if (next.has(codigo)) next.delete(codigo); else next.add(codigo); return next; })}>{s.recolhidas.has(codigo) ? "▶" : "▼"} {l[j]}</button> : <span style={{ whiteSpace: "pre-wrap" }}>{l[j]}</span>;
                              })() : c.id === bloco.coluna_produto ? <CelulaProduto foto={bloco.fotos?.[i] || null}><Celula col={c} v={l[j]} /></CelulaProduto> : <Celula col={c} v={l[j]} vermelho={info.grupo === "financeiro"} />}
                            </td>
                          ))}
                          {info.id === "integridade-estoque" && (
                            <td data-label="Ação" className="rel-noprint">
                              <GerarAjusteIntegridade a={s.acoesIntegridade[i]} lojaAtual={s.me.data?.loja_atual?.id} podeAjustar={s.can("estoque.ajustes.criar")} />
                            </td>
                          )}
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
              <div className="pager rel-noprint">
                <span>
                  Página {s.page} de {s.paginas}
                </span>
                <div className="btns">
                  <BotoesPagina pagina={s.page} total={r?.total} tamanho={s.perPage} paginar={s.setPage} rotulos={["Página anterior", "Próxima página"]} />
                </div>
              </div>
            </>
          )}
        </div>
      )}
    </div>
  );
}

/** Barras divergentes com legenda acessível ao mouse, teclado e toque. */
function GraficoContas({ linhas }: { linhas: string[][] }) {
  const [ocultas, setOcultas] = useState<Set<number>>(new Set());
  const max = Math.max(1, ...linhas.map((l) => Math.abs(Number(l[1]))));
  return (
    <div data-testid="rel-grafico-contas">
      <div style={{ display: "flex", gap: 12, height: 260, alignItems: "stretch", borderBottom: "1px solid var(--border)" }} role="img" aria-label="Saldo por conta bancária">
        <div style={{ display: "flex", flexDirection: "column", justifyContent: "space-between", fontSize: 12 }} aria-hidden="true"><span>{numeroAte(max / 1000, 3)} mil</span><span>0</span><span>−{numeroAte(max / 1000, 3)} mil</span></div>
        {linhas.map((l, i) => <div key={i} style={{ flex: 1, minWidth: 0, position: "relative", opacity: ocultas.has(i) ? 0 : 1 }}><div style={{ position: "absolute", top: "50%", width: "100%", borderTop: "1px solid currentColor" }} /><div title={`${l[0]}: ${brl(l[1])}`} style={{ position: "absolute", left: "20%", width: "60%", height: `${(Math.abs(Number(l[1])) / max) * 45}%`, [Number(l[1]) < 0 ? "top" : "bottom"]: "50%", background: Number(l[1]) < 0 ? "var(--danger, #c24141)" : "var(--accent, #31846b)" }} /></div>)}
      </div>
      <div style={{ display: "flex", flexWrap: "wrap", gap: 8, marginTop: 12 }}>{linhas.map((l, i) => <button key={i} className="btn" style={{ minHeight: 44, maxWidth: "100%", whiteSpace: "normal" }} aria-pressed={!ocultas.has(i)} onClick={() => setOcultas((old) => { const next = new Set(old); if (next.has(i)) next.delete(i); else next.add(i); return next; })}>{l[0]} ({brl(l[1])})</button>)}</div>
    </div>
  );
}
