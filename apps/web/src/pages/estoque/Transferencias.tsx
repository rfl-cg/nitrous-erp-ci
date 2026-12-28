import { comUnidade, LinhaProduto } from "../../ui/LinhaProduto";
import { useFormatosGerais } from "../../lib/gerais";
import { msgErroSimples, msgCampos } from "../../lib/erro";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { imprimirDocumento } from "../../lib/documentos";
import { useSaidaSegura } from "../../lib/saida-segura";
import { ApiError } from "@nitrous/api-client";
import { ArrowLeft, ArrowsLeftRight, Plus, Printer, Receipt, X } from "@phosphor-icons/react";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy, Suspense, useEffect, useState } from "react";
import { brl, dataHoraBR, digits } from "../../lib/format";
import { api, useCan, useMe } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { Drawer, Field, Select, Spinner, useConfirm, useToast } from "../../ui/ui";
import { ChipFiltro } from "../../ui/ChipFiltro";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, erroDoDetalhe } from "../../ui/ErroCarregar";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { CelulaAbrir } from "../../ui/LinkLinha";
import { BuscaItem, custoDoItem, EstoqueTabs, periodoDoMes, PeriodoPicker, TabelaQtd, VazioPeriodo, corpoLinhasQtd, type LinhaQtd, type Periodo } from "./comum";
import { useLojas } from "../../lib/listas-apoio";
import { OQUE } from "../../lib/nomes-apoio";
import { parseNum } from "../../lib/numeros";
import { cabecalhoIdempotencia, useIntencao } from "../../lib/idempotencia";

// EST-02: situação da transferência em dois passos (a «concluida», das instantâneas, não ganha selo)
const SITUACAO: Record<string, string> = { em_transito: "Em trânsito", recebida: "Recebida", recebida_com_divergencia: "Recebida com divergência", cancelada: "Cancelada" };

type Linha = LinhaQtd & { saldoDestino: string; lojas: { loja_id: string; atual?: string }[] };

const TransferenciasCelular = lazy(() => import("./celular/TransferenciasCelular"));
const TransferenciaFormCelular = lazy(() => import("./celular/TransferenciaFormCelular"));

export function TransferenciasLista() {
  return useModoUI() === "celular" ? (
    <Suspense fallback={<Spinner />}>
      <TransferenciasCelular />
    </Suspense>
  ) : (
    <TransferenciasListaDeMesa />
  );
}

function TransferenciasListaDeMesa() {
  const fmt = useFormatosGerais();
  const can = useCan();
  const lojas = useLojas();
  const [periodo, setPeriodo] = useState<Periodo>(periodoDoMes());
  const [f, setF] = useState({ origem: "", destino: "", codigo: "" });
  const [aberto, setAberto] = useState<string | null>(null);
  const q = useQuery({
    queryKey: ["transferencias", f, periodo.de, periodo.ate],
    queryFn: () => api.call(api.client.GET("/transferencias", { params: { query: { loja_origem_id: f.origem || undefined, loja_destino_id: f.destino || undefined, codigo: digits(f.codigo) || undefined, de: periodo.de || undefined, ate: periodo.ate || undefined, per_page: 100 } } })),
    placeholderData: keepPreviousData,
  });
  const nav = useNavigate();
  const toast = useToast();
  const gerarNFe = async (id: string) => {
    try {
      const n = await api.call(api.client.POST("/fiscal/nfe/de-transferencia", { body: { transferencia_id: id } }));
      toast(`Rascunho da NF-e nº ${n.numero} criado`);
      nav({ to: "/fiscal/nfe/$id/editar", params: { id: n.id } });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível gerar a NF-e."), "erro");
    }
  };
  const qc = useQueryClient();
  const { confirm, node: confirmNode } = useConfirm();
  const [recebendo, setRecebendo] = useState(false);
  const [conf, setConf] = useState<Record<number, { qtd: string; motivo: string }>>({});
  const [falta, setFalta] = useState<"perda" | "devolver_origem">("perda");
  const [erros, setErros] = useState<Record<string, string>>({});
  const [ocupado, setOcupado] = useState(false);
  const fechar = () => {
    setAberto(null);
    setRecebendo(false);
    setConf({});
    setErros({});
  };
  const atualizar = () => {
    qc.invalidateQueries({ queryKey: ["transferencias"] });
    qc.invalidateQueries({ queryKey: ["transferencia"] });
    qc.invalidateQueries({ queryKey: ["posicao"] });
  };
  const receber = async (id: string, itens: { ordem?: number; quantidade: string }[]) => {
    setOcupado(true);
    setErros({});
    try {
      const body = {
        resolucao_falta: falta,
        itens: itens.flatMap((it) => {
          const c = conf[it.ordem ?? 0];
          return c && c.qtd !== "" && parseNum(c.qtd) !== parseNum(it.quantidade) ? [{ ordem: it.ordem ?? 0, qtd_recebida: c.qtd, motivo: c.motivo }] : [];
        }),
      };
      const t = await api.call(api.client.POST("/transferencias/{id}/receber", { params: { path: { id } }, body }));
      toast(`Transferência nº ${t.numero} recebida`);
      setRecebendo(false);
      atualizar();
    } catch (e) {
      if (e instanceof ApiError) {
        setErros(e.fields);
        toast(msgCampos(e), "erro");
      } else toast("Não foi possível receber agora.", "erro");
    } finally {
      setOcupado(false);
    }
  };
  const cancelar = async (id: string) => {
    if (!(await confirm("Cancelar a transferência?", "A mercadoria em trânsito volta ao estoque da loja de origem.", "Cancelar transferência", true))) return;
    setOcupado(true);
    try {
      const t = await api.call(api.client.POST("/transferencias/{id}/cancelar", { params: { path: { id } } }));
      toast(`Transferência nº ${t.numero} cancelada: o estoque voltou para a origem`);
      atualizar();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível cancelar agora."), "erro");
    } finally {
      setOcupado(false);
    }
  };
  const det = useQuery({ queryKey: ["transferencia", aberto], enabled: !!aberto, queryFn: () => api.call(api.client.GET("/transferencias/{id}", { params: { path: { id: aberto! } } })) });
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
                    {SITUACAO[t.situacao] && (
                      <span className="pill-t" style={{ marginLeft: 8 }} data-testid="situacao-transferencia">
                        {SITUACAO[t.situacao]}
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
        {erroDoDetalhe(det) && <ErroCarregar q={det} oque="a transferência" />}
        {det.data && (
          <>
            <div className="drawer-head">
              <div className="row1">
                <h2>Transferência nº {det.data.numero}</h2>
                <div className="tools">
                  {can("fiscal.notas.criar") && (
                    <button className="icon-btn" onClick={() => gerarNFe(det.data.id)} aria-label="Gerar NF-e de transferência" title="Gerar NF-e de transferência" data-testid="gerar-nfe-transferencia">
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
                {SITUACAO[det.data.situacao] && (
                  <>
                    {" "}
                    · <b data-testid="situacao-detalhe">{SITUACAO[det.data.situacao]}</b>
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
                          {erros[`itens.${(det.data.itens ?? []).findIndex((x) => x.ordem === it.ordem)}.motivo`] && <small className="err">Informe o motivo da diferença.</small>}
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
                      <button className="btn primary" style={{ minHeight: 44 }} disabled={ocupado} onClick={() => receber(det.data.id, det.data.itens ?? [])} data-testid="confirmar-recebimento">
                        {ocupado ? "Recebendo…" : "Confirmar recebimento"}
                      </button>
                    )}
                    <button className="btn ghost" style={{ minHeight: 44 }} disabled={ocupado} onClick={() => cancelar(det.data.id)} data-testid="cancelar-transferencia">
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
  return useModoUI() === "celular" ? (
    <Suspense fallback={<Spinner />}>
      <TransferenciaFormCelular />
    </Suspense>
  ) : (
    <TransferenciaFormDeMesa />
  );
}

function TransferenciaFormDeMesa() {
  const fmt = useFormatosGerais();
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const me = useMe();
  const lojas = useLojas();
  const [origem, setOrigem] = useState("");
  const [destino, setDestino] = useState("");
  const [linhas, setLinhas] = useState<Linha[]>([]);
  const [obs, setObs] = useState("");
  const [erros, setErros] = useState<Record<string, string>>({});
  const [salvando, setSalvando] = useState(false);
  const intencao = useIntencao();
  // ROB-56: sujo = alguém digitou/trocou a loja (onInput da tela) ou já há produto na lista; as lojas padrão não contam
  const [tocou, setTocou] = useState(false);
  const saida = useSaidaSegura(tocou || linhas.length > 0);
  useEffect(() => {
    if (!origem && me.data?.loja_atual?.id) setOrigem(me.data.loja_atual.id);
  }, [me.data, origem]);
  useEffect(() => {
    if (!destino && lojas.data && origem) setDestino(lojas.data.find((l) => l.id !== origem)?.id ?? "");
  }, [lojas.data, origem, destino]);
  // os lotes escolhidos valem para a loja de origem: trocar a origem desfaz a escolha
  useEffect(() => {
    setLinhas((ls) => (ls.some((l) => l.lotes_saida?.length) ? ls.map((l) => ({ ...l, lotes_saida: undefined })) : ls));
  }, [origem]);
  // saldos acompanham a troca de lojas
  const comSaldos = linhas.map((l) => ({ ...l, saldo: l.lojas.find((x) => x.loja_id === origem)?.atual ?? "0", saldoDestino: l.lojas.find((x) => x.loja_id === destino)?.atual ?? "0" }));
  const adicionar = async (id: string) => {
    if (linhas.some((l) => l.item_id === id)) {
      setLinhas((ls) => ls.map((l) => (l.item_id === id ? { ...l, quantidade: String((parseNum(l.quantidade) || 0) + 1), lotes_saida: undefined } : l)));
      return;
    }
    const p = await custoDoItem(id, "transferencia");
    if (p.possui_variacoes) return toast("Selecione a variação do produto.", "erro");
    setLinhas((ls) => [...ls, { item_id: p.id, foto_id: p.foto_id, nome: p.nome, codigo: p.codigo, unidade: p.unidade_sigla, saldo: "0", saldoDestino: "0", quantidade: "", custo: p.custo_final ?? "", lojas: p.lojas, controla_lote: p.controla_lote }]);
  };
  const total = comSaldos.reduce((s, l) => s + (parseNum(l.quantidade) || 0) * (parseNum(l.custo) || 0), 0);
  const unidades = comSaldos.reduce((s, l) => s + (parseNum(l.quantidade) || 0), 0);
  const nomeLoja = (id: string) => lojas.data?.find((l) => l.id === id)?.nome ?? "";
  const salvar = async (imprimir = false) => {
    setSalvando(true);
    setErros({});
    try {
      const body = { loja_origem_id: origem, loja_destino_id: destino, observacoes: obs, itens: corpoLinhasQtd(linhas, "saida") };
      const t = await intencao(body, (chave) => api.call(api.client.POST("/transferencias", { params: { header: cabecalhoIdempotencia(chave) }, body })));
      qc.invalidateQueries({ queryKey: ["transferencias"] });
      qc.invalidateQueries({ queryKey: ["posicao"] });
      toast(`Transferência nº ${t.numero} salva`);
      saida.liberar();
      if (imprimir) imprimirDocumento(undefined, () => { nav({ to: "/estoque/transferencias" }); });
      else nav({ to: "/estoque/transferencias" });
    } catch (e) {
      if (e instanceof ApiError) {
        setErros(e.fields);
        toast(msgCampos(e), "erro");
      } else toast("Não foi possível salvar agora.", "erro");
    } finally {
      setSalvando(false);
    }
  };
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
            onChange={(ls) => setLinhas(ls.map((l) => ({ ...(linhas.find((x) => x.item_id === l.item_id) as Linha), quantidade: l.quantidade, lotes_saida: l.lotes_saida })))}
            erros={erros}
            saldoLabel={`Saldo em ${nomeLoja(origem)}`}
            extra={{ th: `Saldo em ${nomeLoja(destino)}`, td: (l) => fmt.qtd((l as Linha).saldoDestino) }}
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
          <button className="btn documento-imprimir" onClick={() => salvar(true)} disabled={salvando || !linhas.length}>
            <Printer className="ic" />
            Salvar e imprimir
          </button>
          <button className="btn primary" onClick={() => salvar()} disabled={salvando || !linhas.length} data-testid="salvar-transferencia">
            {salvando ? "Salvando…" : "Transferir"}
          </button>
        </div>
      </div>
    </section>
  );
}
