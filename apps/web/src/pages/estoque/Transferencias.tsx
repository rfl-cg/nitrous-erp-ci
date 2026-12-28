import { comUnidade, LinhaProduto } from "../../ui/LinhaProduto";
import { useFormatosGerais } from "../../lib/gerais";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { imprimirDocumento } from "../../lib/documentos";
import { ArrowLeft, ArrowsLeftRight, Plus, Printer, Receipt, X } from "@phosphor-icons/react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { lazy, useRef } from "react";
import { brl, dataHoraBR, digits } from "../../lib/format";
import { useSaidaSegura } from "../../lib/saida-segura";
import { api, useCan } from "../../lib/session";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { Drawer, Field, Select } from "../../ui/ui";
import { ChipFiltro } from "../../ui/ChipFiltro";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar } from "../../ui/ErroCarregar";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { CelulaAbrir } from "../../ui/LinkLinha";
import { BuscaItem, EstoqueTabs, periodoDoMes, PeriodoPicker, TabelaQtd, VazioPeriodo } from "./comum";
import { SITUACAO_TRANSFERENCIA, useTransferenciaForm, useTransferencias, type LinhaTransferencia } from "./transferenciasRegras";
import { useLojas } from "../../lib/listas-apoio";
import { OQUE } from "../../lib/nomes-apoio";
import { parseNum } from "../../lib/numeros";

const TransferenciasCelular = lazy(() => import("./celular/TransferenciasCelular"));
const TransferenciaFormCelular = lazy(() => import("./celular/TransferenciaFormCelular"));

export function TransferenciasLista() {
  return <VistaPorModo celular={<TransferenciasCelular />} mesa={<TransferenciasListaDeMesa />} />;
}

function TransferenciasListaDeMesa() {
  const fmt = useFormatosGerais();
  const can = useCan();
  const lojas = useLojas();
  const { periodo, setPeriodo, f, setF, aberto, setAberto, det, falhaDetalhe, fechar, recebendo, setRecebendo, conf, setConf, falta, setFalta, erros, gerarNFe, receber, cancelar, ocupado, confirmNode } = useTransferencias({
    periodo: periodoDoMes,
    filtros: () => ({ origem: "", destino: "", codigo: "" }),
    aberto: () => null,
    protegido: false,
  });
  const q = useQuery({
    queryKey: ["transferencias", f, periodo.de, periodo.ate],
    queryFn: () => api.call(api.client.GET("/transferencias", { params: { query: { loja_origem_id: f.origem || undefined, loja_destino_id: f.destino || undefined, codigo: digits(f.codigo) || undefined, de: periodo.de || undefined, ate: periodo.ate || undefined, per_page: 100 } } })),
    placeholderData: keepPreviousData,
  });
  const opLojas = (lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }));
  const nunca = !q.data?.ultimo_em;
  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Estoque</div>
          <h1>Transferências</h1>
        </div>
        <div className="actions">
          <PeriodoPicker valor={periodo} onChange={setPeriodo} />
          {can("estoque.transferencias.criar") && (
            <Link to="/estoque/transferencias/nova" className="btn primary">
              <Plus className="ic" />
              Nova transferência
            </Link>
          )}
        </div>
      </div>
      <EstoqueTabs />
      <ErroApoio consultas={[[lojas, OQUE.lojas]]} />
      {!nunca && (
        <div className="toolbar reveal">
          <label className="filter-input" style={{ width: 160 }}>
            <input value={f.codigo} onChange={(e) => setF({ ...f, codigo: e.target.value })} placeholder="Código" aria-label="Código" inputMode="numeric" />
          </label>
          <ChipFiltro rotulo="Loja de origem" valor={f.origem} opcoes={opLojas} aoEscolher={(v) => setF({ ...f, origem: v })} />
          <ChipFiltro rotulo="Loja de destino" valor={f.destino} opcoes={opLojas} aoEscolher={(v) => setF({ ...f, destino: v })} />
        </div>
      )}
      <AvisoAtualizar q={q} />
      <CorpoDaLista
        q={q}
        oque="as transferências"
        vazio={nunca ? (
          <div className="empty-card reveal">
            <div className="ico">
              <ArrowsLeftRight className="ic" />
            </div>
            <h3>Transfira estoque entre suas lojas</h3>
            <p>A loja de origem dá a saída e a de destino recebe, com histórico nas movimentações dos dois lados.</p>
            <div className="btns">
              {can("estoque.transferencias.criar") && (
                <Link to="/estoque/transferencias/nova" className="btn primary">
                  <Plus className="ic" />
                  Fazer a primeira transferência
                </Link>
              )}
            </div>
            <div className="benef">
              <div>
                <b>Estoque sempre certo</b>
                <small>Saída e entrada no mesmo instante.</small>
              </div>
              <div>
                <b>Histórico completo</b>
                <small>Cada loja registra a movimentação.</small>
              </div>
              <div>
                <b>NF-e de transferência</b>
                <small>Rascunho gerado pela loja de origem, no Fiscal.</small>
              </div>
            </div>
          </div>
        ) : (q.data?.total ?? 0) === 0 ? <VazioPeriodo periodo={periodo} ultimoEm={q.data?.ultimo_em} oque="transferência" artigo="a" onVer={setPeriodo} icon={<ArrowsLeftRight className="ic" />} /> : null}
      >
        <TabelaResponsiva rotulo="Transferências" className="table-wrap reveal" colunas={[{ id: "0", label: "Código", prioridade: 1 }, { id: "1", label: "Loja de origem", prioridade: 1 }, { id: "2", label: "Loja de destino", prioridade: 1 }, { id: "3", label: "Valor total", prioridade: 1 }, { id: "4", label: "NF-e", prioridade: 3 }, { id: "5", label: "Transferido em", prioridade: 2 }]}><table>
            <thead>
              <tr>
                <th>Código</th>
                <th>Loja de origem</th>
                <th>Loja de destino</th>
                <th className="r">Valor total</th>
                <th>NF-e</th>
                <th>Transferido em</th>
              </tr>
            </thead>
            <tbody>
              {q.data?.items.map((t, k) => (
                <tr key={t.id} style={{ ["--i" as string]: k }} {...linhaClicavel(() => setAberto(t.id))}>
                  <td className="mono">
                    <CelulaAbrir aoAbrir={() => setAberto(t.id)}>{t.numero}</CelulaAbrir>
                    {SITUACAO_TRANSFERENCIA[t.situacao] && (
                      <span className="pill-t" style={{ marginLeft: 8 }} data-testid="situacao-transferencia">
                        {SITUACAO_TRANSFERENCIA[t.situacao]}
                      </span>
                    )}
                  </td>
                  <td>{t.loja_origem_nome}</td>
                  <td>{t.loja_destino_nome}</td>
                  <td className="r num">{t.total ? brl(t.total) : "—"}</td>
                  <td className="muted">{t.nfe || "—"}</td>
                  <td>{dataHoraBR(t.criado_em)}</td>
                </tr>
              ))}
            </tbody>
          </table></TabelaResponsiva>
      </CorpoDaLista>
      {confirmNode}
      <Drawer open={!!aberto} onClose={fechar} label="Transferência">
        {falhaDetalhe && <ErroCarregar q={det} oque="a transferência" />}
        {det.data && (
          <>
            <div className="drawer-head">
              <div className="row1">
                <h2>Transferência nº {det.data.numero}</h2>
                <div className="tools">
                  {can("fiscal.notas.criar") && (
                    <button className="icon-btn" onClick={() => void gerarNFe(det.data.id)} aria-label="Gerar NF-e de transferência" title="Gerar NF-e de transferência" data-testid="gerar-nfe-transferencia">
                      <Receipt className="ic" />
                    </button>
                  )}
                  <button className="icon-btn" onClick={() => imprimirDocumento()} aria-label="Imprimir">
                    <Printer className="ic" />
                  </button>
                  <button className="icon-btn" onClick={fechar} aria-label="Fechar">
                    <X className="ic" />
                  </button>
                </div>
              </div>
              <p>
                {det.data.loja_origem_nome} → {det.data.loja_destino_nome} · {dataHoraBR(det.data.criado_em)} · {det.data.feito_por}
                {SITUACAO_TRANSFERENCIA[det.data.situacao] && (
                  <>
                    {" "}
                    · <b data-testid="situacao-detalhe">{SITUACAO_TRANSFERENCIA[det.data.situacao]}</b>
                  </>
                )}
              </p>
            </div>
            <div className="drawer-body">
              <div className="sec">
                <ul className="lp-lista" aria-label={`Itens da transferência nº ${det.data.numero}`}>
                  {det.data.itens?.map((it) => (
                    <LinhaProduto
                      key={it.ordem ?? it.item_id}
                      foto={it.foto_id}
                      nome={it.nome}
                      colunas={[
                        { titulo: "Quantidade", valor: comUnidade(fmt.qtd(it.quantidade), it.unidade) },
                        !!it.custo_unit && { titulo: "Custo", valor: fmt.valorUnit(it.custo_unit) },
                        !!it.subtotal && { titulo: "Total", valor: brl(it.subtotal) },
                      ]}
                    >
                      {it.qtd_recebida && it.qtd_recebida !== it.quantidade && (
                        <small className="err" style={{ display: "block" }} data-testid="divergencia-item">
                          Recebido: {fmt.qtd(it.qtd_recebida)}: {it.motivo}
                        </small>
                      )}
                      {recebendo && (
                        <div style={{ display: "grid", gap: 6, marginTop: 8 }}>
                          <input
                            inputMode="decimal"
                            style={{ minHeight: 44, fontSize: 16 }}
                            aria-label={`Quantidade recebida de ${it.nome}`}
                            placeholder={fmt.qtd(it.quantidade)}
                            value={conf[it.ordem ?? 0]?.qtd ?? ""}
                            onChange={(e) => setConf({ ...conf, [it.ordem ?? 0]: { qtd: e.target.value, motivo: conf[it.ordem ?? 0]?.motivo ?? "" } })}
                            data-testid="qtd-recebida"
                          />
                          {conf[it.ordem ?? 0]?.qtd && parseNum(conf[it.ordem ?? 0].qtd) !== parseNum(it.quantidade) && (
                            <input
                              style={{ minHeight: 44, fontSize: 16 }}
                              aria-label={`Motivo da diferença de ${it.nome}`}
                              placeholder="Motivo da diferença"
                              value={conf[it.ordem ?? 0]?.motivo ?? ""}
                              onChange={(e) => setConf({ ...conf, [it.ordem ?? 0]: { qtd: conf[it.ordem ?? 0]?.qtd ?? "", motivo: e.target.value } })}
                              data-testid="motivo-recebimento"
                            />
                          )}
                          {erros[`ordem.${it.ordem ?? 0}.qtd_recebida`] && <small className="err">{erros[`ordem.${it.ordem ?? 0}.qtd_recebida`]}</small>}
                          {erros[`ordem.${it.ordem ?? 0}.motivo`] && <small className="err">Informe o motivo da diferença.</small>}
                        </div>
                      )}
                    </LinhaProduto>
                  ))}
                </ul>
              </div>
              {det.data.total && (
                <div className="sec">
                  <div className="totals">
                    <span className="t">Total</span>
                    <span className="t num">{brl(det.data.total)}</span>
                  </div>
                </div>
              )}
              {det.data.situacao === "em_transito" && can("estoque.transferencias.criar") && (
                <div className="sec">
                  {recebendo && (
                    <Field label="Em caso de falta de mercadoria" hint="Perda: permanece baixado da origem. Devolver: retorna ao saldo da origem.">
                      <Select value={falta} onChange={(e) => setFalta(e.target.value as "perda" | "devolver_origem")} options={[{ value: "perda", label: "Registrar como perda" }, { value: "devolver_origem", label: "Devolver à loja de origem" }]} aria-label="Em caso de falta de mercadoria" />
                    </Field>
                  )}
                  <div className="actions" style={{ display: "flex", gap: 8, flexWrap: "wrap", marginTop: 8 }}>
                    {!recebendo ? (
                      <button className="btn primary" style={{ minHeight: 44 }} onClick={() => setRecebendo(true)} data-testid="receber-transferencia">
                        Receber
                      </button>
                    ) : (
                      <button className="btn primary" style={{ minHeight: 44 }} disabled={ocupado} onClick={() => void receber(det.data.id, det.data.itens ?? [])} data-testid="confirmar-recebimento">
                        {ocupado ? "Recebendo…" : "Confirmar recebimento"}
                      </button>
                    )}
                    <button className="btn ghost" style={{ minHeight: 44 }} disabled={ocupado} onClick={() => void cancelar(det.data.id)} data-testid="cancelar-transferencia">
                      Cancelar transferência
                    </button>
                  </div>
                </div>
              )}
              {det.data.observacoes && (
                <div className="sec">
                  <h3>Observações internas</h3>
                  <p style={{ margin: 0, whiteSpace: "pre-wrap" }}>{det.data.observacoes}</p>
                </div>
              )}
            </div>
          </>
        )}
      </Drawer>
    </>
  );
}

export function TransferenciaForm() {
  return <VistaPorModo celular={<TransferenciaFormCelular />} mesa={<TransferenciaFormDeMesa />} />;
}

function TransferenciaFormDeMesa() {
  const fmt = useFormatosGerais();
  const liberar = useRef<() => void>(() => {});
  const { lojas, sujo, setTocou, origem, setOrigem, destino, setDestino, linhas, setLinhas, comSaldos, obs, setObs, erros, adicionar, total, unidades, salvar, salvando } = useTransferenciaForm("", () => liberar.current());
  const saida = useSaidaSegura(sujo);
  liberar.current = saida.liberar;
  const nomeLoja = (id: string) => lojas.data?.find((l) => l.id === id)?.nome ?? "";
  const opLojas = (lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }));
  return (
    <section className="view-form" onInput={() => setTocou(true)}>
      {saida.node}
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to="/estoque/transferencias" className="back">
              <ArrowLeft className="ic sm" /> Transferências
            </Link>
          </div>
          <h1>Nova transferência</h1>
        </div>
      </div>
      <div className="form-body" style={{ marginTop: 20, maxWidth: 1100 }}>
        <section className="fsec reveal">
          <header>
            <h2>Lojas</h2>
            <p>Origem e destino da mercadoria. O valor total é calculado pelo custo dos produtos.</p>
          </header>
          <ErroApoio consultas={[[lojas, OQUE.lojas]]} />
          <div className="swap">
            <Field label="Loja de origem" req hint="Loja que registra a saída" error={erros.loja_origem_id}>
              <Select value={origem} onChange={(e) => setOrigem(e.target.value)} options={opLojas} aria-label="Loja de origem" />
            </Field>
            <button className="icon-btn" type="button" aria-label="Inverter lojas" title="Inverter" onClick={() => (setTocou(true), setOrigem(destino), setDestino(origem))}>
              <ArrowsLeftRight className="ic" />
            </button>
            <Field label="Loja de destino" req hint="Loja que recebe a mercadoria" error={erros.loja_destino_id}>
              <Select value={destino} onChange={(e) => setDestino(e.target.value)} options={opLojas} aria-label="Loja de destino" />
            </Field>
          </div>
          {opLojas.length < 2 && (
            <div className="note warn" style={{ marginTop: 12 }}>
              Cadastre outra loja em Configurações › Lojas para transferir estoque.
            </div>
          )}
        </section>
        <section className="fsec reveal">
          <header>
            <h2>Produtos</h2>
            <p>O saldo das duas lojas aparece ao lado.</p>
          </header>
          <TabelaQtd
            nome="Itens da transferência"
            lotes="saida"
            lojaId={origem}
            linhas={comSaldos}
            onChange={(ls) => setLinhas(ls.map((l) => ({ ...(linhas.find((x) => x.item_id === l.item_id) as LinhaTransferencia), quantidade: l.quantidade, lotes_saida: l.lotes_saida })))}
            erros={erros}
            saldoLabel={`Saldo em ${nomeLoja(origem)}`}
            extra={{ th: `Saldo em ${nomeLoja(destino)}`, td: (l) => fmt.qtd((l as LinhaTransferencia).saldoDestino) }}
          />
          <div className="addrow">
            <BuscaItem tipo="produto" onPick={(s) => adicionar(s.id)} />
          </div>
          {erros.itens && <small className="err">{erros.itens}</small>}
          <div className="tot-line">
            <span>
              {linhas.length} produtos · {fmt.qtd(unidades)} unidades
            </span>
            <span>
              Valor total <b data-testid="total-transferencia">{comSaldos.some((l) => l.custo === "") ? "—" : brl(total)}</b>
            </span>
          </div>
        </section>
        <section className="fsec reveal">
          <header>
            <h2>Observações internas</h2>
            <p>Incluídas na impressão A4 da transferência.</p>
          </header>
          <textarea rows={3} style={{ width: "100%" }} value={obs} onChange={(e) => setObs(e.target.value)} aria-label="Observações" />
        </section>
      </div>
      <div className="savebar" style={{ marginLeft: 0, maxWidth: 1100 }}>
        <span className="muted">{origem && destino && origem !== destino ? `Saída em ${nomeLoja(origem)} e entrada em ${nomeLoja(destino)} ao salvar` : "Selecione lojas diferentes"}</span>
        <div className="actions">
          <Link to="/estoque/transferencias" className="btn ghost">
            Cancelar
          </Link>
          <button className="btn documento-imprimir" onClick={() => void salvar(true)} disabled={salvando || !linhas.length}>
            <Printer className="ic" />
            Salvar e imprimir
          </button>
          <button className="btn primary" onClick={() => void salvar(false)} disabled={salvando || !linhas.length} data-testid="salvar-transferencia">
            {salvando ? "Salvando…" : "Transferir"}
          </button>
        </div>
      </div>
    </section>
  );
}
