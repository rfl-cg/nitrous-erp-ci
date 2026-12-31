import { usePrefLocal } from "../../../lib/prefs-local";
import { SeloAssinaturaXML } from "../../../ui/SeloAssinaturaXML";
import { ApiError } from "@nitrous/api-client";
import { ArrowLeft, ArrowsClockwise, Copy, DotsThree, DotsThreeVertical, DownloadSimple, Export, Envelope, Eye, FileCode, FileZip, Funnel, GearSix, PencilSimple, Plus, Printer, Prohibit, Receipt, Trash, WhatsappLogo, X } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { lerTodasAsPaginas, salvarCsv } from "../../../lib/csv";
import { brl, dataHoraBR, digits, formatDoc, iniciaisAttrs, contagem, plural } from "../../../lib/format";
import { api, useCan, useMe, usePodeImprimir } from "../../../lib/session";
import { useListaPaginada } from "../../../lib/useListaPaginada";
import { Empty, Field, Popover, Select, Spinner, Tabs, useToast, ThAcoes } from "../../../ui/ui";
import { gatilhoMais } from "../../../ui/GatilhoMais";
import { ColunasMenu, alternarNaLista } from "../../../ui/ColunasMenu";
import { CorpoDaLista } from "../../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, erroDoDetalhe, estadoDaLista } from "../../../ui/ErroCarregar";
import { OQUE } from "../../../lib/nomes-apoio";
import { CarregarMais } from "../../../ui/ListaCartoes";
import { linhaClicavel } from "../../../ui/linhaClicavel";
import { LinkLinha } from "../../../ui/LinkLinha";
import { useExportarCsv } from "../../../ui/useExportarCsv";
import { useExportacao } from "../../../ui/useExportacao";
import { LinkPublico } from "../../../ui/LinkPublico";
import { rotuloAcaoNotaServico } from "../../../lib/auditoria-rotulos";
import { usePacoteContador } from "../PacoteContadorEntrada";
import { dataBRd, FiscalTabs, periodoDoMes, PeriodoPicker, Selo, VazioPeriodo, type Periodo } from "../comum";
import { ImportarNFSeModal } from "../ImportarNFSe";
import { useAcoesNfse } from "./acoes";
import { IMUNIDADES, nomeNatureza, NfseTabs, STATUS_NFSE, useConfigNFSe, type NotaServicoResumo } from "./comum";
import { resumoObra } from "./ObraCampos";
import { useDebouncedValor } from "../../../lib/debounce";
import { virgula } from "../../../lib/numeros";
import { CampoBusca, MAX_SUGESTOES } from "../../../ui/CampoBusca";

const COLUNAS = { numero: "Nº RPS", nfse: "Nº NFS-e", pedido: "Venda", data: "Data", cliente: "Cliente", natureza: "Natureza da operação", valor: "Valor", situacao: "Situação", serie: "Série", loja: "Loja" } as const;
type Col = keyof typeof COLUNAS;
const PADRAO: Col[] = ["numero", "nfse", "data", "cliente", "natureza", "valor", "situacao"];
const JA_EMITIDA = "Esta NFS-e já foi enviada e não pode ser editada.";
const SITUACOES = ["aberta", "enviando", "aprovada", "reprovada", "cancelada", "denegada"] as const;

export function NotasServicoLista() {
  const pacote = usePacoteContador();
  const qc = useQueryClient();
  const can = useCan();
  const podeImp = usePodeImprimir()("fiscal.nfse");
  const toast = useToast();
  const nav = useNavigate();
  const me = useMe();
  const acoes = useAcoesNfse();
  const podeEnviar = can("fiscal.nfse.emitir") || can("fiscal.nfse.editar");
  const config = useConfigNFSe(me.data?.loja_atual.id);
  const [periodo, setPeriodo] = useState<Periodo>(periodoDoMes());
  const [q, setQ] = useState("");
  const busca = useDebouncedValor(q, 250);
  const [sit, setSit] = useState("");
  const [avancada, setAvancada] = useState(false);
  const [f, setF] = useState({ rps: "", numero: "", nome: "", documento: "" });
  const [sel, setSel] = useState<string[]>([]);
  const [emLote, setEmLote] = useState(false);
  const [importar, setImportar] = useState(false);
  const [cols, setCols] = usePrefLocal<Col[]>("colunas-fiscal-nfse", PADRAO, (v): v is Col[] => Array.isArray(v));

  const query = { q: busca || undefined, situacao: (sit || undefined) as "aberta" | undefined, de: periodo.de || undefined, ate: periodo.ate || undefined, rps: Number(f.rps) || undefined, numero: f.numero || undefined, nome: f.nome || undefined, documento: f.documento || undefined };
  const lista = useListaPaginada(["nfse-notas", query], (page, per_page) => api.call(api.client.GET("/fiscal/nfse", { params: { query: { ...query, page, per_page } } })));
  const itens = lista.data?.items ?? [];
  const mostrar = (c: Col) => cols.includes(c);
  const producao = config.data?.ambiente === 1;

  const { baixar, baixando, node: nodeExportacao } = useExportacao();
  /** Só o que tem NFS-e (aprovada ou cancelada) vai para o PDF e para o ZIP. */
  const emitidasSelecionadas = (max: number, verbo: string) => {
    const ids = itens.filter((r) => sel.includes(r.id) && (r.status === "aprovada" || r.status === "cancelada")).map((r) => r.id);
    if (ids.length === 0) toast("Selecione notas aprovadas ou canceladas.", "erro");
    else if (ids.length > max) toast(`${verbo} no máximo ${max} notas por vez.`, "erro");
    else return ids;
    return null;
  };
  const imprimirSelecionadas = () => {
    const ids = emitidasSelecionadas(50, "Imprima");
    if (ids) void baixar("/fiscal/nfse/danfse/pdf", { corpo: { ids }, nomePadrao: "danfse.pdf", falha: "Não foi possível gerar o PDF." });
  };
  const exportarXMLs = () => {
    const ids = emitidasSelecionadas(500, "Exporte");
    if (ids) void baixar("/fiscal/nfse/xmls", { corpo: { ids }, nomePadrao: "xml-nfse.zip", falha: "Não foi possível exportar os XMLs." }, { pedir: "/fiscal/nfse/xmls/aprovacao" });
  };
  const { exportar, exportando } = useExportarCsv(async () => {
    const itens = await lerTodasAsPaginas((page, per_page) => api.call(api.client.GET("/fiscal/nfse", { params: { query: { ...query, page, per_page } } })), { avisar: toast });
    const linhas = [["RPS", "Série", "NFS-e", "Data", "Cliente", "Natureza", "Valor", "Situação", "Loja"], ...itens.map((x) => [x.numero, x.serie, x.numero_nfse, dataHoraBR(x.emissao), x.tomador_nome, x.natureza_nome, virgula(x.valor), STATUS_NFSE[x.status]?.nome ?? x.status, x.loja_nome])];
    salvarCsv(linhas, "nfse.csv");
  }, "Não foi possível exportar a planilha.");
  const emitirSelecionadas = async () => {
    // a substituta cancela outra nota: só sai uma a uma, com confirmação
    const prontas = itens.filter((r) => sel.includes(r.id) && r.editavel && !r.substitui_id);
    if (prontas.length === 0) return toast("Selecione notas em aberto ou reprovadas (as substitutas são emitidas uma a uma).", "erro");
    setEmLote(true);
    let ok = 0;
    for (const r of prontas) {
      try {
        const n = await api.call(api.client.POST("/fiscal/nfse/{id}/emitir", { params: { path: { id: r.id } } }));
        if (n.status === "aprovada") ok++;
      } catch (e) {
        if (!(e instanceof ApiError)) break;
      }
    }
    setEmLote(false);
    acoes.invalidar();
    setSel([]);
    toast(`${ok} de ${prontas.length} NFS-e ${plural(ok, "emitida", "emitidas")}${ok < prontas.length ? ". Abra as não emitidas para ver o motivo." : ""}`, ok < prontas.length ? "erro" : undefined);
  };
  const editar = (r: NotaServicoResumo) => (r.editavel ? nav({ to: "/fiscal/nfse/$id/editar", params: { id: r.id } }) : toast(JA_EMITIDA, "erro"));

  const filtrosAtivos = Object.values(f).filter(Boolean).length;
  const novoBtn = can("fiscal.nfse.criar") && (
    <Link to="/fiscal/nfse/novo" className="btn primary" data-testid="nova-nfse">
      <Plus className="ic" />
      Nova NFS-e
    </Link>
  );
  const pendencias = config.data?.pendencias ?? [];

  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Fiscal</div>
          <h1>Notas de serviços (NFS-e)</h1>
        </div>
        <div className="actions">
          <Popover
            align="right"
            trigger={gatilhoMais({ contagem: sel.length })}
          >
            {(close) => (
              <>
                {sel.length === 0 && <div className="it muted" style={{ cursor: "default" }}>Selecione na lista para ações em lote</div>}
                {sel.length > 0 && can("fiscal.nfse.emitir") && (
                  <button className="it" disabled={emLote} onClick={() => (close(), emitirSelecionadas())} data-testid="emitir-selecionadas">
                    <Receipt className="ic" />
                    Emitir selecionadas
                  </button>
                )}
                {sel.length > 0 && podeImp && (
                  <button className="it" onClick={() => (close(), imprimirSelecionadas())} aria-disabled={baixando || undefined} data-testid="imprimir-selecionadas">
                    <Printer className="ic" />
                    Imprimir selecionadas
                  </button>
                )}
                {sel.length > 0 && can("fiscal.nfse.exportar") && (
                  <button className="it" onClick={() => (close(), exportarXMLs())} aria-disabled={baixando || undefined} data-testid="exportar-xmls-nfse">
                    <FileZip className="ic" />
                    Exportar XMLs
                  </button>
                )}
                {can("fiscal.nfse.exportar") && (
                  <button className="it" onClick={() => (close(), void exportar())} aria-disabled={exportando || undefined}>
                    <Export className="ic" />
                    {exportando ? "Exportando…" : "Exportar planilha"}
                  </button>
                )}
                {can("fiscal.nfse.criar") && (
                  <button className="it" onClick={() => (close(), setImportar(true))} data-testid="importar-xmls-nfse">
                    <FileCode className="ic" />
                    Importar XMLs
                  </button>
                )}
                {pacote.menuItem(close)}
                <Link to="/fiscal/nfse/configuracoes" className="it" onClick={close}>
                  <GearSix className="ic" />
                  Configurações da NFS-e
                </Link>
                <Link to="/fiscal/auxiliares" className="it" onClick={close}>
                  <FileCode className="ic" />
                  Certificado digital
                </Link>
                {sel.length > 0 && can("fiscal.nfse.excluir") && (
                  <button className="it" style={{ color: "var(--danger)" }} onClick={() => (close(), acoes.excluir(sel).then((ok) => { if (ok) setSel([]); }))}>
                    <Trash className="ic" />
                    Excluir {contagem(sel.length, "selecionada", "selecionadas")}
                  </button>
                )}
              </>
            )}
          </Popover>
          <ColunasMenu
            colunas={(Object.keys(COLUNAS) as Col[]).map((c) => ({ id: c, rotulo: COLUNAS[c] }))}
            visiveis={cols}
            aoAlternar={(c, marcada) => setCols(alternarNaLista(cols, c as Col, marcada))}
          />
          {pacote.botao}
          <PeriodoPicker valor={periodo} onChange={setPeriodo} proximo />
          {novoBtn}
        </div>
      </div>
      <FiscalTabs />
      <NfseTabs />
      {/* UX-51: sem a configuração somem as pendências e o aviso de emissor simulado, e a tela parece pronta para emitir */}
      <ErroApoio consultas={[[config, OQUE.configNFSe]]} />
      {config.data && pendencias.length > 0 && (
        <div className="note warn fis-aviso reveal" style={{ marginTop: 12 }} data-testid="pendencias-nfse">
          <b>A emissão da NFS-e ainda não está pronta nesta loja</b>
          <ul>
            {pendencias.map((p) => (
              <li key={p}>{p}</li>
            ))}
          </ul>
          <Link to="/fiscal/nfse/configuracoes" className="btn" style={{ alignSelf: "flex-start", marginTop: 6 }}>
            Configurar a emissão
          </Link>
        </div>
      )}
      {config.data?.emissor === "simulado" && (
        <div className="fis-banner reveal" style={{ marginTop: 12 }}>
          <span>
            Emissor <b>simulado</b>: as notas não vão à Sefin Nacional e não têm validade fiscal.
          </span>
        </div>
      )}
      <div className="toolbar reveal">
        <CampoBusca
          valor={q} aoMudar={setQ} rotulo="Buscar NFS-e" placeholder="Cliente, CPF/CNPJ, número ou descrição"
          sugestoes={{
            buscar: async (t, signal) => (await api.call(api.client.GET("/fiscal/nfse", { params: { query: { ...query, q: t, page: 1, per_page: MAX_SUGESTOES } }, signal }))).items ?? [],
            linha: (r) => ({
              titulo: `${r.numero_nfse ? `NFS-e nº ${r.numero_nfse}` : `DPS nº ${r.numero}`} · ${r.tomador_nome}`,
              detalhe: [dataBRd(r.emissao.slice(0, 10)), r.natureza_nome].filter(Boolean).join(" · "),
              colunas: [{ titulo: "Valor", valor: brl(r.valor) }],
            }),
            abrir: (r) => nav({ to: "/fiscal/nfse/$id", params: { id: r.id } }),
          }}
        />
        <Select value={sit} onChange={(e) => setSit(e.target.value)} placeholder="Todas as situações" options={SITUACOES.map((value) => ({ value, label: STATUS_NFSE[value].nome }))} aria-label="Situação" style={{ width: 200 }} />
        <button className={`chip ${filtrosAtivos ? "on" : ""}`} onClick={() => setAvancada(!avancada)} aria-expanded={avancada}>
          <Funnel className="ic" />
          Busca avançada{filtrosAtivos > 0 && `: ${filtrosAtivos}`}
        </button>
      </div>
      {avancada && (
        <section className="fsec reveal" style={{ marginBottom: 14 }}>
          <div className="fgrid g4">
            <Field label="RPS">
              <input className="num" value={f.rps} onChange={(e) => setF({ ...f, rps: digits(e.target.value) })} aria-label="RPS" />
            </Field>
            <Field label="Número da NFS-e">
              <input className="num" value={f.numero} onChange={(e) => setF({ ...f, numero: digits(e.target.value) })} aria-label="Número da NFS-e" />
            </Field>
            <Field label="Razão social ou nome">
              <input value={f.nome} onChange={(e) => setF({ ...f, nome: e.target.value })} aria-label="Razão social ou nome" />
            </Field>
            <Field label="CPF ou CNPJ">
              <input value={f.documento} onChange={(e) => setF({ ...f, documento: e.target.value })} aria-label="CPF ou CNPJ" />
            </Field>
          </div>
          <div style={{ display: "flex", justifyContent: "flex-end", marginTop: 10 }}>
            <button className="btn ghost" onClick={() => setF({ rps: "", numero: "", nome: "", documento: "" })}>
              <X className="ic" />
              Limpar filtros
            </button>
          </div>
        </section>
      )}
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="as NFS-e"
        vazio={itens.length === 0 ? <VazioPeriodo periodo={periodo} ultimoEm={lista.data?.ultimo_em} oque="registro de NFS-e" artigo="o" onVer={setPeriodo} icon={<Receipt className="ic" />} acao={novoBtn} /> : null}
      >
        <>
          <div className="table-wrap reveal">
            <table aria-label="Notas de serviços (NFS-e)">
              <thead>
                <tr>
                  <th style={{ width: 36 }}>
                    <input type="checkbox" aria-label="Selecionar todas" checked={sel.length === itens.length} onChange={(e) => setSel(e.target.checked ? itens.map((c) => c.id) : [])} />
                  </th>
                  {mostrar("numero") && <th>Nº RPS</th>}
                  {mostrar("serie") && <th>Série</th>}
                  {mostrar("nfse") && <th>Nº NFS-e</th>}
                  {mostrar("pedido") && <th>Venda</th>}
                  {mostrar("data") && <th>Data</th>}
                  {mostrar("cliente") && <th>Cliente</th>}
                  {mostrar("natureza") && <th>Natureza da operação</th>}
                  {mostrar("loja") && <th>Loja</th>}
                  {mostrar("valor") && <th className="r">Valor</th>}
                  {mostrar("situacao") && <th>Situação</th>}
                  <ThAcoes />
                </tr>
              </thead>
              <tbody>
                {itens.map((r, k) => (
                  <tr key={r.id} style={{ ["--i" as string]: k }} className={sel.includes(r.id) ? "sel" : ""} {...linhaClicavel(() => nav({ to: "/fiscal/nfse/$id", params: { id: r.id } }), { href: `/fiscal/nfse/${r.id}` })} data-testid="linha-nfse">
                    <td>
                      <input type="checkbox" aria-label={`Selecionar nº ${r.numero}`} checked={sel.includes(r.id)} onChange={(e) => setSel(e.target.checked ? [...sel, r.id] : sel.filter((x) => x !== r.id))} />
                    </td>
                    {mostrar("numero") && <td className="mono"><LinkLinha href={`/fiscal/nfse/${r.id}`}>{r.numero}</LinkLinha></td>}
                    {mostrar("serie") && <td className="mono">{r.serie}</td>}
                    {mostrar("nfse") && <td className="mono">{r.numero_nfse || <span className="muted">—</span>}</td>}
                    {mostrar("pedido") && (
                      <td>
                        {r.pedido_id ? (
                          <Link to="/vendas/$id" params={{ id: r.pedido_id }} className="mono">
                            #{r.pedido_numero}
                          </Link>
                        ) : (
                          <span className="muted">—</span>
                        )}
                      </td>
                    )}
                    {mostrar("data") && <td>{dataBRd(r.emissao.slice(0, 10))}</td>}
                    {mostrar("cliente") && (
                      <td>
                        <div className="cell-name" {...iniciaisAttrs(r.tomador_nome)}>
                          <b>{r.tomador_nome || "Sem tomador identificado"}</b>
                        </div>
                      </td>
                    )}
                    {mostrar("natureza") && <td>{r.natureza_nome || <span className="muted">—</span>}</td>}
                    {mostrar("loja") && <td>{r.loja_nome}</td>}
                    {mostrar("valor") && <td className="r num">{brl(r.valor)}</td>}
                    {mostrar("situacao") && (
                      <td>
                        <Selo s={STATUS_NFSE[r.status] ?? { nome: r.status, cor: "cinza" }} />
                        {r.simulada && <span className="nfse-sim">simulada</span>}
                        {r.substitui_id && (
                          <span className="pill-t" title="Substitui outra NFS-e">
                            substituta
                          </span>
                        )}
                        {r.origem === "importada" && (
                          <span className="pill-t" title="Emitida em outro sistema e importada pelo XML">
                            importada
                          </span>
                        )}
                        <SeloAssinaturaXML verificacao={r.verificacao_xml} motivo nfse />
                      </td>
                    )}
                    <td>
                      <div className="row-act">
                        <Link to="/fiscal/nfse/$id" params={{ id: r.id }} className="icon-btn" aria-label={`Visualizar nº ${r.numero}`}>
                          <Eye className="ic" />
                        </Link>
                        {can("fiscal.nfse.editar") && (
                          <button className="icon-btn" onClick={() => editar(r)} aria-label={`Editar nº ${r.numero}`}>
                            <PencilSimple className="ic" />
                          </button>
                        )}
                        <Popover
                          align="right"
                          trigger={({ toggle, ref, open }) => (
                            <button ref={ref} className="icon-btn" onClick={toggle} aria-expanded={open} aria-label={`Ações do nº ${r.numero}`}>
                              <DotsThreeVertical className="ic" />
                            </button>
                          )}
                        >
                          {(close) => (
                            <>
                              {r.editavel && can("fiscal.nfse.emitir") && (
                                <button className="it" onClick={() => (close(), acoes.emitir(r.id, r.numero, producao, !!r.substitui_id))} data-testid="emitir-linha">
                                  <Receipt className="ic" />
                                  Emitir NFS-e
                                </button>
                              )}
                              {r.chave && podeImp && (
                                <button className="it" onClick={() => (close(), acoes.imprimir(r.id))}>
                                  <Printer className="ic" />
                                  Imprimir DANFSe
                                </button>
                              )}
                              {r.status === "aprovada" && podeEnviar && (
                                <button className="it" onClick={() => (close(), acoes.abrirEmail(r.id, r.numero))} data-testid="email-linha">
                                  <Envelope className="ic" />
                                  Enviar por e-mail
                                </button>
                              )}
                              {r.status === "aprovada" && podeEnviar && (
                                <button className="it" onClick={() => (close(), void acoes.enviarWhatsApp(r.id))} data-testid="whatsapp-linha">
                                  <WhatsappLogo className="ic" />
                                  Enviar por WhatsApp
                                </button>
                              )}
                              {(r.chave || r.status === "enviando") && (
                                <button className="it" onClick={() => (close(), acoes.baixarXML(r.id))} aria-disabled={acoes.baixando || undefined}>
                                  <DownloadSimple className="ic" />
                                  Baixar XML
                                </button>
                              )}
                              {can("fiscal.nfse.criar") && (
                                <button className="it" onClick={() => (close(), acoes.duplicar(r.id))}>
                                  <Copy className="ic" />
                                  Duplicar NFS-e
                                </button>
                              )}
                              {r.status === "aprovada" && can("fiscal.nfse.emitir") && (
                                <button className="it" onClick={() => (close(), acoes.abrirCancelamento(r.id, r.numero))}>
                                  <Prohibit className="ic" />
                                  Cancelar NFS-e
                                </button>
                              )}
                              {can("fiscal.nfse.excluir") && (
                                <button className="it" style={{ color: r.editavel ? "var(--danger)" : undefined }} disabled={!r.editavel} onClick={() => (close(), acoes.excluir([r.id]))}>
                                  <Trash className="ic" />
                                  Excluir
                                </button>
                              )}
                            </>
                          )}
                        </Popover>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div className="table-foot reveal">
            <span>
              Registros · <b>{lista.data?.total}</b> no total
            </span>
            <span>
              Soma <b className="num">{brl(lista.data?.soma)}</b>
            </span>
          </div>
          <CarregarMais lista={lista} />
        </>
      </CorpoDaLista>
      {pacote.janela}
      {acoes.node}
      {nodeExportacao}
      <ImportarNFSeModal open={importar} onClose={() => setImportar(false)} sentido="emitida" onImportado={() => qc.invalidateQueries({ queryKey: ["nfse-notas"] })} />
    </>
  );
}

// ---------- Visualizar ----------

type Aba = "tomador" | "servico" | "valores" | "retorno" | "envios" | "historico";

export function NotaServicoVer({ id }: { id: string }) {
  const can = useCan();
  const podeImp = usePodeImprimir()("fiscal.nfse");
  const nav = useNavigate();
  const toast = useToast();
  const acoes = useAcoesNfse();
  const podeEnviar = can("fiscal.nfse.emitir") || can("fiscal.nfse.editar");
  const [aba, setAba] = useState<Aba>("servico");
  const nota = useQuery({ queryKey: ["nfse-nota", id], queryFn: () => api.call(api.client.GET("/fiscal/nfse/{id}", { params: { path: { id } } })) });
  const eventos = useQuery({ queryKey: ["nfse-eventos", id], queryFn: () => api.call(api.client.GET("/fiscal/nfse/{id}/eventos", { params: { path: { id } } })) });
  const envios = useQuery({ queryKey: ["nfse-envios", id], enabled: aba === "envios", queryFn: () => api.call(api.client.GET("/fiscal/nfse/{id}/envios", { params: { path: { id } } })) });
  const n = nota.data;
  if (nota.isLoading) return <Spinner />;
  if (erroDoDetalhe(nota)) return <ErroCarregar q={nota} oque="a NFS-e" />;
  if (!n) return <Empty title="NFS-e não encontrada" text="Ela pode ter sido excluída." action={<Link to="/fiscal/nfse" className="btn">Voltar</Link>} />;
  const t = n.totais;
  const tom = n.tomador;
  const producao = n.ambiente === 1;
  const editar = () => (n.editavel ? nav({ to: "/fiscal/nfse/$id/editar", params: { id } }) : toast(JA_EMITIDA, "erro"));
  const imposto = (rotulo: string, v: string) => (
    <>
      <dt>{rotulo}</dt>
      <dd>{brl(v)}</dd>
    </>
  );
  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to="/fiscal/nfse" className="back">
              <ArrowLeft className="ic sm" /> Notas de serviços
            </Link>
          </div>
          <h1>
            NFS-e nº {n.numero} <Selo s={STATUS_NFSE[n.status] ?? { nome: n.status, cor: "cinza" }} />
          </h1>
          <small className="muted">
            Criada em {dataHoraBR(n.criado_em)} por {n.criado_por || "—"}
          </small>
        </div>
        <div className="actions">
          {n.editavel && can("fiscal.nfse.emitir") && (
            <button className="btn primary" disabled={n.avisos.length > 0} onClick={() => acoes.emitir(id, n.numero, producao, !!n.substitui)} data-testid="emitir-nfse">
              <Receipt className="ic" />
              Emitir NFS-e
            </button>
          )}
          {n.pode_consultar && can("fiscal.nfse.emitir") && (
            <button className="btn" onClick={() => acoes.consultar(id)} data-testid="consultar-nfse">
              Consultar na Sefin
            </button>
          )}
          <Popover
            align="right"
            trigger={({ toggle, ref, open }) => (
              <button ref={ref} className="btn" onClick={toggle} aria-expanded={open} data-testid="menu-editar">
                Editar <DotsThree className="ic" />
              </button>
            )}
          >
            {(close) => (
              <>
                {can("fiscal.nfse.editar") && (
                  <button className="it" onClick={() => (close(), editar())} data-testid="editar-nfse">
                    <PencilSimple className="ic" />
                    Editar NFS-e
                  </button>
                )}
                {can("fiscal.nfse.criar") && (
                  <button className="it" onClick={() => (close(), acoes.duplicar(id))}>
                    <Copy className="ic" />
                    Duplicar NFS-e
                  </button>
                )}
                {n.pode_substituir && can("fiscal.nfse.emitir") && can("fiscal.nfse.criar") && (
                  <button className="it" onClick={() => (close(), acoes.abrirSubstituicao(id, n.numero_nfse || n.numero))} data-testid="substituir-nfse">
                    <ArrowsClockwise className="ic" />
                    Substituir NFS-e
                  </button>
                )}
                {n.pode_cancelar && can("fiscal.nfse.emitir") && (
                  <>
                    <div className="sep" />
                    <button className="it" onClick={() => (close(), acoes.abrirCancelamento(id, n.numero))} data-testid="cancelar-nfse">
                      <Prohibit className="ic" />
                      Cancelar NFS-e
                    </button>
                  </>
                )}
                {can("fiscal.nfse.excluir") && n.editavel && (
                  <button className="it" style={{ color: "var(--danger)" }} onClick={() => (close(), acoes.excluir([id]).then((ok) => { if (ok) nav({ to: "/fiscal/nfse" }); }))}>
                    <Trash className="ic" />
                    Excluir rascunho
                  </button>
                )}
              </>
            )}
          </Popover>
          <Popover
            align="right"
            trigger={({ toggle, ref, open }) => (
              <button ref={ref} className="btn" onClick={toggle} aria-expanded={open}>
                Compartilhar <DotsThree className="ic" />
              </button>
            )}
          >
            {(close) => (
              <>
                {podeImp && (
                  <button className="it" disabled={!n.chave} onClick={() => (close(), acoes.imprimir(id))} data-testid="imprimir-danfse">
                    <Printer className="ic" />
                    Imprimir DANFSe
                  </button>
                )}
                <button className="it" disabled={(!n.chave && n.status !== "enviando") || acoes.baixando} onClick={() => (close(), acoes.baixarXML(id))}>
                  <DownloadSimple className="ic" />
                  Baixar XML
                </button>
                {podeEnviar && (
                  <button className="it" disabled={n.status !== "aprovada"} onClick={() => (close(), acoes.abrirEmail(id, n.numero, tom?.email))} data-testid="enviar-email">
                    <Envelope className="ic" />
                    Por e-mail
                  </button>
                )}
                {podeEnviar && (
                  <button className="it" disabled={n.status !== "aprovada"} onClick={() => (close(), void acoes.enviarWhatsApp(id))} data-testid="enviar-whatsapp">
                    <WhatsappLogo className="ic" />
                    Por WhatsApp
                  </button>
                )}
              </>
            )}
          </Popover>
        </div>
      </div>
      {n.simulada && (
        <div className="note warn reveal" style={{ marginBottom: 14 }}>
          Esta NFS-e foi emitida pelo emissor <b>simulado</b>: não foi enviada à Sefin Nacional e não tem validade fiscal.
        </div>
      )}
      {(n.status === "aprovada" || n.status === "cancelada") && (
        <div className="reveal" style={{ marginBottom: 14 }}>
          <LinkPublico tipo="nfse" id={id} pode={podeEnviar} mostrarLink />
        </div>
      )}
      {n.substitui && (
        <div className="note reveal" style={{ marginBottom: 14 }} data-testid="nota-substitui">
          Esta nota substitui a{" "}
          <Link to="/fiscal/nfse/$id" params={{ id: n.substitui.id }}>
            NFS-e nº {n.substitui.numero_nfse || n.substitui.numero}
          </Link>
          {n.status !== "aprovada" && n.status !== "cancelada" && ": ela só é cancelada quando a Sefin autorizar esta."}
        </div>
      )}
      {n.substituida_por && (
        <div className="note warn reveal" style={{ marginBottom: 14 }} data-testid="nota-substituida">
          {n.substituida_por.status === "aprovada" || n.substituida_por.status === "cancelada" ? "Substituída pela " : "Substituição em andamento: "}
          <Link to="/fiscal/nfse/$id" params={{ id: n.substituida_por.id }}>
            {n.substituida_por.numero_nfse ? `NFS-e nº ${n.substituida_por.numero_nfse}` : `nota nº ${n.substituida_por.numero}`}
          </Link>
        </div>
      )}
      {n.status === "reprovada" && n.motivo && (
        <div className="note warn reveal" style={{ marginBottom: 14 }} data-testid="motivo-reprovacao">
          <b>Reprovada.</b> {n.motivo} Corrija o rascunho e emita novamente.
        </div>
      )}
      {n.status === "enviando" && (
        <div className="note warn reveal" style={{ marginBottom: 14 }}>
          A nota foi enviada, mas a resposta da Sefin não foi recebida. Use <b>Consultar na Sefin</b> antes de enviar novamente.
        </div>
      )}
      {!!n.informativos?.length && (
        <div className="note warn fis-aviso reveal" style={{ marginBottom: 14 }} data-testid="informativos-nfse">
          <ul>
            {n.informativos.map((a) => (
              <li key={a}>{a}</li>
            ))}
          </ul>
        </div>
      )}
      {n.editavel && n.avisos.length > 0 && (
        <div className="note warn fis-aviso reveal" style={{ marginBottom: 14 }} data-testid="avisos-nfse">
          <b>Antes de emitir</b>
          <ul>
            {n.avisos.map((a, i) => (
              <li key={i}>{a}</li>
            ))}
          </ul>
        </div>
      )}
      <div className="ped-ver">
        <div>
          <div className="ped-card reveal">
            <div className="top">
              <div>
                <small>
                  RPS nº {n.numero} · série {n.serie}
                </small>
                <b>{dataHoraBR(n.emissao)}</b>
              </div>
            </div>
            <div className="valor num">
              <sup>R$</sup>
              {virgula(t.liquido)}
            </div>
            <small className="muted">Total líquido: valor a pagar pelo tomador</small>
            <dl className="kv-l" style={{ marginTop: 12 }}>
              <dt>Situação</dt>
              <dd>{STATUS_NFSE[n.status]?.nome ?? n.status}</dd>
              {n.verificacao_xml && <>
                <dt>Assinatura do XML</dt>
                <dd><SeloAssinaturaXML verificacao={n.verificacao_xml} motivo nfse /></dd>
              </>}
              <dt>Nº da NFS-e</dt>
              <dd className="mono">{n.numero_nfse || "—"}</dd>
              <dt>Tomador</dt>
              <dd>{tom?.nome || "Sem tomador identificado"}</dd>
              {n.pedido_id && (
                <>
                  <dt>Venda</dt>
                  <dd>
                    <Link to="/vendas/$id" params={{ id: n.pedido_id }}>
                      #{n.pedido_numero}
                    </Link>
                  </dd>
                </>
              )}
              <dt>Loja</dt>
              <dd>{n.loja_nome}</dd>
              <dt>Ambiente</dt>
              <dd>{n.ambiente === 1 ? "Produção" : "Homologação"}</dd>
              <dt>Atualizada em</dt>
              <dd>{dataHoraBR(n.atualizado_em)}</dd>
            </dl>
          </div>
        </div>
        <div>
          <Tabs
            className="reveal"
            value={aba}
            onChange={setAba}
            items={[
              { value: "servico", label: "Serviço" },
              { value: "tomador", label: "Tomador" },
              { value: "valores", label: "Valores" },
              { value: "retorno", label: "Retorno da Sefin" },
              { value: "envios", label: "Envios" },
              { value: "historico", label: "Histórico" },
            ]}
          />
          <div className="ped-card" style={{ marginTop: 12 }}>
            {aba === "servico" && (
              <dl className="kv-l">
                <dt>Descrição</dt>
                <dd style={{ whiteSpace: "pre-wrap" }}>{n.descricao || "—"}</dd>
                <dt>Natureza da operação</dt>
                <dd>{nomeNatureza(n.natureza)}</dd>
                {n.tipo_imunidade != null && (
                  <>
                    <dt>Imunidade</dt>
                    <dd>{IMUNIDADES.find((i) => i.value === String(n.tipo_imunidade))?.label ?? n.tipo_imunidade}</dd>
                  </>
                )}
                {n.processo_suspensao && (
                  <>
                    <dt>Processo da suspensão</dt>
                    <dd>{n.processo_suspensao}</dd>
                  </>
                )}
                <dt>Código de tributação nacional</dt>
                <dd className="mono">{n.codigo_tributacao || "—"}</dd>
                <dt>Código de tributação municipal</dt>
                <dd className="mono">{n.codigo_municipal || "—"}</dd>
                <dt>Código NBS</dt>
                <dd className="mono">{n.nbs || "—"}</dd>
                <dt>CNAE</dt>
                <dd className="mono">{n.cnae || "—"}</dd>
                <dt>Município da incidência</dt>
                <dd>{n.municipio_incidencia_nome || n.municipio_incidencia || "—"}</dd>
                <dt>Competência</dt>
                <dd>{dataBRd(n.competencia)}</dd>
                {n.obra && (
                  <>
                    <dt>Obra</dt>
                    <dd data-testid="nota-obra">{resumoObra(n.obra)}</dd>
                  </>
                )}
                {n.informacoes && (
                  <>
                    <dt>Informações complementares</dt>
                    <dd style={{ whiteSpace: "pre-wrap" }}>{n.informacoes}</dd>
                  </>
                )}
              </dl>
            )}
            {aba === "tomador" &&
              (tom ? (
                <>
                  <h3 style={{ margin: "0 0 4px" }}>{tom.nome}</h3>
                  <dl className="kv-l">
                    <dt>CPF/CNPJ</dt>
                    <dd>{formatDoc(tom.documento) || "—"}</dd>
                    <dt>Inscrição municipal</dt>
                    <dd>{tom.im || "—"}</dd>
                    <dt>Telefone</dt>
                    <dd>{tom.telefone || "—"}</dd>
                    <dt>E-mail</dt>
                    <dd>{tom.email || "—"}</dd>
                    <dt>Endereço</dt>
                    <dd>
                      {[tom.logradouro, tom.numero, tom.complemento, tom.bairro].filter(Boolean).join(", ") || "—"}
                      <br />
                      {[tom.cidade, tom.uf, tom.cep].filter(Boolean).join(" · ")}
                    </dd>
                  </dl>
                </>
              ) : (
                <p className="muted">NFS-e sem tomador identificado.</p>
              ))}
            {aba === "valores" && (
              <dl className="kv-l fis-imp">
                {imposto("Valor dos serviços", t.servicos)}
                {imposto("Deduções", t.deducoes)}
                {imposto("Descontos", t.descontos)}
                {imposto("Base de cálculo do ISS", t.base)}
                <dt>Alíquota do ISS</dt>
                <dd>{n.aliquota_iss}%</dd>
                {imposto(n.iss_retido ? "ISS (retido pelo tomador)" : "ISS", t.iss)}
                {imposto("IR", t.ir)}
                {imposto("CSLL", t.csll)}
                {imposto("COFINS", t.cofins)}
                {imposto("PIS", t.pis)}
                {imposto("INSS", t.inss)}
                {imposto("Total retido", t.retido)}
                <dt>
                  <b>Total líquido</b>
                </dt>
                <dd>
                  <b>{brl(t.liquido)}</b>
                </dd>
                <dt>Descontar impostos do valor total</dt>
                <dd>{n.descontar_impostos ? "Sim" : "Não"}</dd>
              </dl>
            )}
            {aba === "retorno" && (
              <dl className="kv-l">
                <dt>Chave de acesso</dt>
                <dd className="mono" style={{ wordBreak: "break-all" }}>{n.chave || "Ainda não emitida"}</dd>
                <dt>Id da DPS</dt>
                <dd className="mono" style={{ wordBreak: "break-all" }}>{n.id_dps || "—"}</dd>
                <dt>Número da NFS-e</dt>
                <dd className="mono">{n.numero_nfse || "—"}</dd>
                <dt>Autorizada em</dt>
                <dd>{n.autorizada_em ? dataHoraBR(n.autorizada_em) : "—"}</dd>
                {n.cancelada_em && (
                  <>
                    <dt>Cancelada em</dt>
                    <dd>{dataHoraBR(n.cancelada_em)}</dd>
                    <dt>Justificativa</dt>
                    <dd>{n.motivo_cancelamento || "—"}</dd>
                  </>
                )}
                <dt>Mensagem da Sefin</dt>
                <dd>{n.motivo || "—"}</dd>
              </dl>
            )}
            {aba === "envios" &&
              (estadoDaLista(envios, false) === "erro" ? (
                <ErroCarregar q={envios} oque="os envios" />
              ) : (envios.data ?? []).length === 0 ? (
                <Empty title="Ainda não há envios" text="O histórico de mensagens enviadas desta NFS-e aparece aqui." />
              ) : (
                <ul className="timeline-v" data-testid="lista-envios">
                  {(envios.data ?? []).map((e) => (
                    <li key={e.id}>
                      {e.status === "enviado" ? "E-mail enviado" : "Falha no envio"} para {e.destino}
                      {e.anexos.length > 0 && ` com ${e.anexos.join(" e ")}`}
                      {e.erro && `: ${e.erro}`}
                      <small>
                        {dataHoraBR(e.criado_em)} · {e.ator_nome}
                      </small>
                    </li>
                  ))}
                </ul>
              ))}
            {aba === "historico" && estadoDaLista(eventos, false) === "erro" && <ErroCarregar q={eventos} oque="o histórico" />}
            {aba === "historico" && (
              <ul className="timeline-v">
                {(eventos.data ?? []).map((e) => (
                  <li key={e.id}>
                    {rotuloAcaoNotaServico(e.acao).texto}
                    <small>
                      {dataHoraBR(e.criado_em)} · {e.ator_nome}
                    </small>
                  </li>
                ))}
              </ul>
            )}
          </div>
        </div>
      </div>
      {acoes.node}
    </>
  );
}
