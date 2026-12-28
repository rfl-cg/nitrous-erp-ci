import { useFormatosGerais } from "../../lib/gerais";
import { doEndereco } from "../../lib/filtro-endereco";
import { usePrefLocal } from "../../lib/prefs-local";
import { msgErroSimples } from "../../lib/erro";
import { SeloAssinaturaXML } from "../../ui/SeloAssinaturaXML";
import { abrirWhatsApp, linkWhatsApp } from "../../lib/whatsapp";
import { FinanceiroNota } from "./FinanceiroNota";
import { Contingencias } from "./Contingencias";
import { usePacoteContador } from "./PacoteContadorEntrada";
import { ArrowLeft, ArrowsClockwise, CheckCircle, Copy, DotsThree, DotsThreeVertical, DownloadSimple, Envelope, Export, Eye, FileCode, Funnel, LinkSimple, PaperPlaneTilt, PencilSimple, Plus, Printer, Prohibit, Receipt, Trash, WhatsappLogo, X } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { lerTodasAsPaginas, salvarCsv, esperarVez } from "../../lib/csv";
import { avisoPopupBloqueado, brl, dataHoraBR, digits, formatDoc, iniciaisAttrs, contagem } from "../../lib/format";
import { api, useCan, useMe, usePodeImprimir } from "../../lib/session";
import { useListaPaginada } from "../../lib/useListaPaginada";
import { CarregarMais, TabelaResponsiva, type ColunaResponsiva, col5Cel } from "../../ui/ListaCartoes";
import { ListaEnvios } from "../../ui/ListaEnvios";
import { Empty, Field, Motivo, Popover, Select, Spinner, Tabs, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { gatilhoMais } from "../../ui/GatilhoMais";
import { useBaixarArquivo } from "../../ui/useBaixarArquivo";
import { ColunasMenu, alternarNaLista } from "../../ui/ColunasMenu";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, ErroOpcoes, erroDoDetalhe, estadoDaLista } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { LinkLinha } from "../../ui/LinkLinha";
import { useCopiar } from "../../ui/useCopiar";
import { LinkPublico } from "../../ui/LinkPublico";
import { useExportarCsv } from "../../ui/useExportarCsv";
import { EmailModal } from "./EmailModal";
import { AgendarRetorno } from "../agenda/AgendarRetorno";
import { TarefasDaConta } from "../agenda/TarefasDaConta";
import { CancelarModal, RegularizarModal, CartaModal, CartasModal, ConciliarModal, imprimirDanfe, InutilizarModal, ResultadoLote, useEmissao, VinculoPagamentoModal } from "./emissao";
import { AvisoServidorReserva, OfertaServidorReserva } from "./svc";
import { dataBRd, FiscalTabs, periodoDoMes, MODELO, num, PeriodoPicker, Selo, seloNota, STATUS_NOTA, useConfigFiscal, VazioPeriodo, type Modelo, type NotaResumo, type Periodo } from "./comum";
import { useDebouncedValor } from "../../lib/debounce";
import { pesoTela, virgula } from "../../lib/numeros";
import { comUnidade, juntar, LinhaProduto } from "../../ui/LinhaProduto";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";

const COLUNAS = { numero: "Nº", pedido: "Pedido", data: "Data", destinatario: "Destinatário", natureza: "Natureza da operação", tipo: "Tipo", valor: "Valor", situacao: "Situação", serie: "Série", loja: "Loja" } as const;
type Col = keyof typeof COLUNAS;
const PADRAO: Col[] = ["numero", "pedido", "data", "destinatario", "natureza", "valor", "situacao"];
/** Ordem das colunas na tabela e no cartão. */
const ORDEM: Col[] = ["numero", "serie", "pedido", "data", "destinatario", "natureza", "tipo", "loja", "valor", "situacao"];
const JA_EMITIDA = "Esta nota já foi emitida e não pode ser editada.";

const dicaDuplicarDevolucao = "Use a devolução registrada para gerar ou consultar a NF-e vinculada.";

export function NotasLista({ modelo }: { modelo: Modelo }) {
  const [copiarComAviso] = useCopiar();
  const pacote = usePacoteContador();
  const M = MODELO[modelo];
  const can = useCan();
  const podeImp = usePodeImprimir()("fiscal.notas");
  const podeEnviarEmail = can("fiscal.notas.emitir|fiscal.notas.editar"); // SEG-45: o envio por e-mail exige emitir ou editar notas (o service confere o mesmo)
  const qc = useQueryClient();
  const toast = useToast();
  const { baixar, baixando } = useBaixarArquivo();
  const nav = useNavigate();
  const { confirm, node } = useConfirm();
  // CEL-03: o Início do celular chega com ?situacao=rejeitada, em todo o período
  const [situacaoDoEndereco] = useState(() => doEndereco("situacao"));
  const [periodo, setPeriodo] = useState<Periodo>(situacaoDoEndereco ? { de: "", ate: "", rotulo: "Todo o período" } : periodoDoMes());
  const [q, setQ] = useState("");
  const busca = useDebouncedValor(q, 250);
  const [sit, setSit] = useState(situacaoDoEndereco);
  const [avancada, setAvancada] = useState(false);
  const [f, setF] = useState({ numero: "", nome: "", documento: "" });
  const [sel, setSel] = useState<string[]>([]);
  const emissao = useEmissao(modelo);
  const [cancelando, setCancelando] = useState<{ id: string; numero: number } | null>(null);
  const [corrigindo, setCorrigindo] = useState<{ id: string; numero: number } | null>(null);
  const [enviando, setEnviando] = useState<{ id: string; numero: number } | null>(null);
  const [lojaInutilizacao, setLojaInutilizacao] = useState<string>();
  const lojaId = useMe().data?.loja_atual.id;
  const configFiscal = useConfigFiscal(lojaId);
  const config = configFiscal.data;
  const ufEmitente = config && config.loja_id === lojaId ? config.uf : undefined;
  // Só a BA muda a ação; se a configuração não carregar (rede, 403), a ação segue como sempre foi nas outras UFs.
  const inutilizacaoPronta = ufEmitente !== undefined || configFiscal.isError;
  const somenteHistorico = ufEmitente === "BA";
  const [cartas, setCartas] = useState(false);
  const [lote, setLote] = useState<Awaited<ReturnType<typeof emissao.emitirLote>>>(null);
  const [emitindo, setEmitindo] = useState<string[]>([]);
  const chaveCols = `colunas-fiscal-${modelo}`;
  const [cols, setCols] = usePrefLocal<Col[]>(chaveCols, PADRAO, (v): v is Col[] => Array.isArray(v));
  const query = { q: busca || undefined, situacao: (sit || undefined) as "rascunho" | undefined, de: periodo.de || undefined, ate: periodo.ate || undefined, numero: Number(f.numero) || undefined, nome: f.nome || undefined, documento: f.documento || undefined };
  const lista = useListaPaginada(["fiscal-notas", modelo, query], (page, per_page) => api.call(api.client.GET(M.api as "/fiscal/nfe", { params: { query: { ...query, page, per_page } } })));
  const itens = lista.data?.items ?? [];
  const mostrar = (c: Col) => cols.includes(c) && (c !== "pedido" || modelo === 55);
  const c5 = (id: Col, base = "") => col5Cel(1 + ORDEM.filter(mostrar).indexOf(id), base); // 5ª célula da linha (UI-08)
  const invalidar = () => qc.invalidateQueries({ queryKey: ["fiscal-notas"] });
  const EMITIDA = (r: NotaResumo) => r.status === "autorizada" || r.status === "cancelada";
  const emitirUma = async (id: string) => {
    setEmitindo((x) => [...x, id]);
    await emissao.emitir(id);
    setEmitindo((x) => x.filter((i) => i !== id));
  };
  const emitirSelecionadas = async () => {
    const ids = itens
      .filter((r) => sel.includes(r.id) && r.editavel)
      .sort((a, b) => a.numero - b.numero)
      .map((r) => r.id);
    if (ids.length === 0) return toast("Selecione notas em rascunho ou rejeitadas.", "erro");
    if (!(await confirm(`Emitir ${ids.length === 1 ? "a nota selecionada" : `as ${ids.length} notas selecionadas`}?`, "Cada nota é assinada e enviada à SEFAZ, uma por vez, na ordem do número.", "Emitir"))) return;
    setEmitindo(ids);
    const r = await emissao.emitirLote(ids);
    setEmitindo([]);
    if (r) {
      setLote(r);
      setSel([]);
    }
  };
  const xmlsSelecionados = async () => {
    const alvo = itens.filter((r) => sel.includes(r.id) && EMITIDA(r));
    if (alvo.length === 0) return toast("Selecione notas já emitidas.", "erro");
    for (const r of alvo) {
      // a vez não veio (outro download segurou a guarda por ~30 s): avisa e para, em vez de pular a nota calado
      if (!(await esperarVez(() => baixarXML(r)))) return toast("Não foi possível baixar todos os XMLs. Tente novamente.", "erro");
    }
  };
  const pdfsSelecionados = async () => {
    const ids = itens.filter((r) => sel.includes(r.id) && (EMITIDA(r) || r.status === "denegada")).map((r) => r.id);
    if (ids.length === 0) return toast("Selecione notas já emitidas.", "erro");
    if (ids.length > 50) return toast("Exporte no máximo 50 notas por vez.", "erro");
    await baixar(`${M.api}/danfes/pdf`, { corpo: { ids }, nomePadrao: modelo === 55 ? "danfes-nfe.zip" : "danfes-nfce.zip", falha: "Não foi possível exportar os PDFs." });
  };
  const linkDanfe = (r: NotaResumo) => `${location.origin}/nfe/danfe/${r.token}`;
  const semLink = () => toast("Esta nota não tem link ativo. Abra a nota para gerar um novo.", "erro"); // LINK-01
  const whatsapp = (r: NotaResumo) => (r.token ? abrirWhatsApp(linkWhatsApp(undefined, `${M.nome} nº ${r.numero}: ${linkDanfe(r)}`), avisoPopupBloqueado(toast)) : semLink());
  const copiarLink = (r: NotaResumo) => (r.token ? copiarComAviso(linkDanfe(r), { ok: "Link do DANFE copiado", falha: "Não foi possível copiar o link." }) : semLink());

  const excluir = async (ids: string[]) => {
    if (!(await confirm(`Excluir ${ids.length === 1 ? "o rascunho" : `${ids.length} rascunhos`}?`, "Apenas rascunhos podem ser excluídos. O número é reaproveitado quando era o último.", "Excluir", true))) return;
    try {
      const r = await api.call(api.client.POST(`${M.api}/excluir` as "/fiscal/nfe/excluir", { body: { ids } }));
      toast(contagem(r.afetadas, "excluído", "excluídos"));
      setSel([]);
      invalidar();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    }
  };
  const duplicar = async (id: string) => {
    try {
      const n = await api.call(api.client.POST(`${M.api}/{id}/duplicar` as "/fiscal/nfe/{id}/duplicar", { params: { path: { id } } }));
      toast(`Rascunho nº ${n.numero} criado`);
      invalidar();
      nav({ to: `${M.rota}/$id/editar`, params: { id: n.id } });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível duplicar."), "erro");
    }
  };
  const baixarXML = (r: NotaResumo) => baixar(`${M.api}/${r.id}/xml`, { falha: "Não foi possível baixar o XML." });
  const baixarPDF = (r: NotaResumo) => baixar(`${M.api}/${r.id}/danfe/pdf`, { falha: "Não foi possível baixar o PDF." });
  const { exportar, exportando } = useExportarCsv(async () => {
    const itens = await lerTodasAsPaginas((page, per_page) => api.call(api.client.GET(M.api as "/fiscal/nfe", { params: { query: { ...query, page, per_page } } })), { avisar: toast });
    const linhas = [["Número", "Série", "Data", "Destinatário", "Natureza", "Valor", "Situação", "Loja"], ...itens.map((x) => [x.numero, x.serie, dataHoraBR(x.emissao), x.destinatario_nome, x.natureza_nome, virgula(x.total), STATUS_NOTA[x.status]?.nome ?? x.status, x.loja_nome])];
    salvarCsv(linhas, `${M.plural.toLowerCase()}.csv`);
  }, "Não foi possível exportar a planilha.");
  const editar = (r: NotaResumo) => (r.editavel ? nav({ to: `${M.rota}/$id/editar`, params: { id: r.id } }) : toast(JA_EMITIDA, "erro"));

  const menuMais = (close: () => void) => (
    <>
      {sel.length === 0 && <div className="it muted" style={{ cursor: "default" }}>Selecione na lista para ações em lote</div>}
      {sel.length > 0 && (
        <>
          {can("fiscal.notas.emitir") && (
            <button className="it" onClick={() => (close(), emitirSelecionadas())} data-testid="emitir-selecionadas">
              <PaperPlaneTilt className="ic" />
              Emitir selecionadas
            </button>
          )}
          {podeImp && (
            <button className="it" onClick={() => (close(), imprimirDanfe(modelo, sel, avisoPopupBloqueado(toast)))}>
              <Printer className="ic" />
              Imprimir DANFEs
            </button>
          )}
          <button className="it" onClick={() => (close(), xmlsSelecionados())} aria-disabled={baixando || undefined}>
            <FileCode className="ic" />
            Exportar XMLs
          </button>
          {podeImp && (
            <button className="it" onClick={() => (close(), pdfsSelecionados())} aria-disabled={baixando || undefined}>
              <DownloadSimple className="ic" />
              Exportar PDFs dos DANFE
            </button>
          )}
        </>
      )}
      {can("fiscal.notas.criar") && (
        <Link to="/fiscal/importar-xml" className="it" onClick={close}>
          <FileCode className="ic" />
          Importar XMLs
        </Link>
      )}
      {modelo === 55 && (
        <button className="it" onClick={() => (close(), setCartas(true))} data-testid="abrir-cartas">
          <Envelope className="ic" />
          Cartas de correção
        </button>
      )}
      {can("fiscal.notas.cancelar") && inutilizacaoPronta && (
        <button className="it" onClick={() => (close(), setLojaInutilizacao(lojaId))} data-testid={somenteHistorico ? "abrir-historico-inutilizacoes" : "abrir-inutilizar"}>
          <Prohibit className="ic" />
          {somenteHistorico ? "Numerações inutilizadas" : "Inutilizar numeração"}
        </button>
      )}
      {pacote.menuItem(close)}
      <div className="sep" />
      {can("fiscal.notas.exportar") && (
        <button className="it" onClick={() => (close(), void exportar())} aria-disabled={exportando || undefined}>
          <Export className="ic" />
          {exportando ? "Exportando…" : "Exportar planilha"}
        </button>
      )}
      <Link to="/fiscal/auxiliares" className="it" onClick={close}>
        <FileCode className="ic" />
        Certificado digital
      </Link>
      {sel.length > 0 && can("fiscal.notas.excluir") && (
        <button className="it" style={{ color: "var(--danger)" }} onClick={() => (close(), excluir(sel))}>
          <Trash className="ic" />
          Excluir {contagem(sel.length, "selecionada", "selecionadas")}
        </button>
      )}
    </>
  );

  // celular: cartão com Nº, destinatário, valor e situação; o resto vira campo secundário (prioridade 3 só aparece no cartão se tiver valor)
  const colunasResp: ColunaResponsiva[] = [
    { id: "sel", label: "", prioridade: 1, papel: "selecao" },
    ...ORDEM.filter(mostrar).map((c): ColunaResponsiva => ({ id: c, label: c === "numero" ? "Nº" : COLUNAS[c], prioridade: ({ numero: 1, destinatario: 1, valor: 1, situacao: 1, data: 2 } as Partial<Record<Col, 1 | 2>>)[c] ?? 3 })),
    { id: "acoes", label: "", prioridade: 1, papel: "acoes" },
  ];
  const filtrosAtivos = Object.values(f).filter(Boolean).length;
  const novoBtn = can("fiscal.notas.criar") && (
    <Link to={`${M.rota}/novo`} className="btn primary" data-testid={`nova-${modelo}`}>
      <Plus className="ic" />
      Nova {M.nome}
    </Link>
  );

  return (
    <>
      <Contingencias key={modelo} modelo={modelo} />
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Fiscal</div>
          <h1>{M.titulo}</h1>
        </div>
        <div className="actions">
          <Popover
            align="right"
            trigger={gatilhoMais({ contagem: sel.length })}
          >
            {menuMais}
          </Popover>
          <ColunasMenu
            colunas={(Object.keys(COLUNAS) as Col[]).filter((c) => c !== "pedido" || modelo === 55).map((c) => ({ id: c, rotulo: COLUNAS[c] }))}
            visiveis={cols}
            aoAlternar={(c, marcada) => setCols(alternarNaLista(cols, c as Col, marcada))}
          />
          {pacote.botao}
          <PeriodoPicker valor={periodo} onChange={setPeriodo} proximo />
          {novoBtn}
        </div>
      </div>
      <FiscalTabs />
      <div className="toolbar reveal">
        <CampoBusca
          valor={q} aoMudar={setQ} rotulo={`Buscar ${M.nome}`} placeholder="Destinatário, CPF/CNPJ, número ou chave"
          sugestoes={{
            buscar: async (t, signal) => (await api.call(api.client.GET(M.api as "/fiscal/nfe", { params: { query: { ...query, q: t, page: 1, per_page: MAX_SUGESTOES } }, signal }))).items ?? [],
            linha: (r) => ({
              titulo: `${M.nome} nº ${r.numero} · ${r.destinatario_nome || "Consumidor"}`,
              detalhe: [dataBRd(r.emissao.slice(0, 10)), r.natureza_nome].filter(Boolean).join(" · "),
              colunas: [{ titulo: "Total", valor: brl(r.total) }],
            }),
            abrir: (r) => nav({ to: `${M.rota}/$id`, params: { id: r.id } }),
          }}
        />
        <Select
          value={sit}
          onChange={(e) => setSit(e.target.value)}
          placeholder="Todas as situações"
          options={Object.entries(STATUS_NOTA).map(([value, s]) => ({ value, label: s.nome }))}
          aria-label="Situação"
          style={{ width: 200 }}
        />
        <button className={`chip ${filtrosAtivos ? "on" : ""}`} onClick={() => setAvancada(!avancada)} aria-expanded={avancada}>
          <Funnel className="ic" />
          Busca avançada{filtrosAtivos > 0 && `: ${filtrosAtivos}`}
        </button>
      </div>
      {avancada && (
        <section className="fsec reveal" style={{ marginBottom: 14 }}>
          <div className="fgrid g4">
            <Field label="Número">
              <input className="num" value={f.numero} onChange={(e) => setF({ ...f, numero: digits(e.target.value) })} aria-label="Número" />
            </Field>
            <Field label="Razão social ou nome" span={2}>
              <input value={f.nome} onChange={(e) => setF({ ...f, nome: e.target.value })} aria-label="Razão social ou nome" />
            </Field>
            <Field label="CPF ou CNPJ">
              <input value={f.documento} onChange={(e) => setF({ ...f, documento: e.target.value })} aria-label="CPF ou CNPJ" />
            </Field>
          </div>
          <div style={{ display: "flex", justifyContent: "flex-end", marginTop: 10 }}>
            <button className="btn ghost" onClick={() => setF({ numero: "", nome: "", documento: "" })}>
              <X className="ic" />
              Limpar filtros
            </button>
          </div>
        </section>
      )}
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="as notas"
        vazio={itens.length === 0 ? <VazioPeriodo periodo={periodo} ultimoEm={lista.data?.ultimo_em} oque={`registro de ${M.nome}`} artigo="o" onVer={setPeriodo} icon={<Receipt className="ic" />} acao={novoBtn} /> : null}
      >
        <>
          <TabelaResponsiva rotulo={M.titulo}
            paginada
            total={lista.data?.total}
            className="table-wrap reveal"
            colunas={colunasResp}
            reiniciar={JSON.stringify([periodo, busca, sit, query.numero, query.nome, query.documento, itens.map((r) => r.id)])}
            lote={{
              quantidade: sel.length,
              limpar: () => setSel([]),
              acoes: (
                <Popover
                  align="right"
                  trigger={gatilhoMais({ rotulo: "Ações", testid: "lote-acoes", classe: "btn" })}
                >
                  {menuMais}
                </Popover>
              ),
            }}
          >
            <table>
              <thead>
                <tr>
                  <th style={{ width: 36 }}>
                    <input type="checkbox" aria-label="Selecionar todas" checked={sel.length === itens.length} onChange={(e) => setSel(e.target.checked ? itens.map((c) => c.id) : [])} />
                  </th>
                  {mostrar("numero") && <th className={c5("numero")}>Nº</th>}
                  {mostrar("serie") && <th className={c5("serie")}>Série</th>}
                  {mostrar("pedido") && <th className={c5("pedido")}>Pedido</th>}
                  {mostrar("data") && <th className={c5("data")}>Data</th>}
                  {mostrar("destinatario") && <th className={c5("destinatario")}>Destinatário</th>}
                  {mostrar("natureza") && <th className={c5("natureza")}>Natureza da operação</th>}
                  {mostrar("tipo") && <th className={c5("tipo")}>Tipo</th>}
                  {mostrar("loja") && <th className={c5("loja")}>Loja</th>}
                  {mostrar("valor") && <th className={c5("valor", "r")}>Valor</th>}
                  {mostrar("situacao") && <th className={c5("situacao")}>Situação</th>}
                  <ThAcoes />
                </tr>
              </thead>
              <tbody>
                {itens.map((r, k) => (
                  <tr key={r.id} style={{ ["--i" as string]: k }} className={sel.includes(r.id) ? "sel" : ""} {...linhaClicavel(() => nav({ to: `${M.rota}/$id`, params: { id: r.id } }), { href: `${M.rota}/${r.id}` })} data-testid={`linha-nota-${modelo}`}>
                    <td>
                      <input type="checkbox" aria-label={`Selecionar nº ${r.numero}`} checked={sel.includes(r.id)} onChange={(e) => setSel(e.target.checked ? [...sel, r.id] : sel.filter((x) => x !== r.id))} />
                    </td>
                    {mostrar("numero") && <td className={c5("numero", "mono")}><LinkLinha href={`${M.rota}/${r.id}`}>{r.numero}</LinkLinha></td>}
                    {mostrar("serie") && <td className={c5("serie", "mono")}>{r.serie}</td>}
                    {mostrar("pedido") && (
                      <td className={c5("pedido")}>
                        {r.pedido_id ? (
                          <Link to="/vendas/$id" params={{ id: r.pedido_id }} className="mono">
                            #{r.pedido_numero}
                          </Link>
                        ) : (
                          <span className="muted">—</span>
                        )}
                      </td>
                    )}
                    {mostrar("data") && <td className={c5("data")}>{dataBRd(r.emissao.slice(0, 10))}</td>}
                    {mostrar("destinatario") && (
                      <td className={c5("destinatario")}>
                        <div className="cell-name" {...iniciaisAttrs(r.destinatario_nome || (modelo === 65 ? "Consumidor" : ""))}>
                          <b>{r.destinatario_nome || (modelo === 65 ? "Consumidor" : "—")}</b>
                        </div>
                      </td>
                    )}
                    {mostrar("natureza") && <td className={c5("natureza")}>{r.natureza_nome || <span className="muted">—</span>}</td>}
                    {mostrar("tipo") && <td className={c5("tipo")}>{r.tipo_operacao === 0 ? "Entrada" : "Saída"}</td>}
                    {mostrar("loja") && <td className={c5("loja")}>{r.loja_nome}</td>}
                    {mostrar("valor") && <td className={c5("valor", "r num")}>{brl(r.total)}</td>}
                    {mostrar("situacao") && (
                      // o selo «Autorizada com alerta» é mais largo: a célula quebra linha e o «simulação» desce, sem estourar a tabela
                      <td className={c5("situacao")} style={r.com_alerta ? { whiteSpace: "normal" } : undefined}>
                        <span title={r.motivo || undefined} data-testid={r.com_alerta ? `selo-alerta-${r.numero}` : undefined} style={r.com_alerta ? { whiteSpace: "nowrap" } : undefined}>
                          <Selo s={seloNota(r)} />
                        </span>
                        {r.simulado && <span className="pill-t">simulação</span>}
                        {r.origem === "importada" && <span className="pill-t">importada</span>}
                        {r.contingencia && <span className="pill-t" data-testid={`selo-svc-${r.numero}`}>{SELO_CONTINGENCIA[r.contingencia] ?? r.contingencia}</span>}
                        {r.status === "rejeitada" && r.motivo && (
                          <small className="muted" style={{ display: "block", maxWidth: 260 }}>
                            {r.motivo}
                          </small>
                        )}
                      </td>
                    )}
                    <td>
                      <div className="row-act">
                        <Link to={`${M.rota}/$id`} params={{ id: r.id }} className="icon-btn" aria-label={`Visualizar nº ${r.numero}`}>
                          <Eye className="ic" />
                        </Link>
                        {can("fiscal.notas.editar") && (
                          <button className="icon-btn" onClick={() => editar(r)} aria-label={`Editar nº ${r.numero}`}>
                            <PencilSimple className="ic" />
                          </button>
                        )}
                        {r.editavel && can("fiscal.notas.emitir") && (
                          <button className="icon-btn" onClick={() => emitirUma(r.id)} disabled={emitindo.includes(r.id)} aria-label={`Emitir nº ${r.numero}`} data-testid={`emitir-${r.numero}`}>
                            <PaperPlaneTilt className="ic" />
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
                              {podeImp && (
                                <button className="it" onClick={() => (close(), imprimirDanfe(modelo, [r.id], avisoPopupBloqueado(toast)))}>
                                  <Printer className="ic" />
                                  Imprimir DANFE
                                </button>
                              )}
                              {podeImp && (
                                <button className="it" onClick={() => (close(), baixarPDF(r))} aria-disabled={baixando || undefined}>
                                  <DownloadSimple className="ic" />
                                  Baixar PDF
                                </button>
                              )}
                              {EMITIDA(r) && (
                                <>
                                  {podeEnviarEmail && (
                                    <button className="it" onClick={() => (close(), setEnviando({ id: r.id, numero: r.numero }))}>
                                      <Envelope className="ic" />
                                      Enviar por e-mail
                                    </button>
                                  )}
                                  <button className="it" onClick={() => (close(), whatsapp(r))}>
                                    <WhatsappLogo className="ic" />
                                    Enviar por WhatsApp
                                  </button>
                                  <button className="it" onClick={() => (close(), copiarLink(r))}>
                                    <LinkSimple className="ic" />
                                    Copiar link do DANFE
                                  </button>
                                </>
                              )}
                              {r.chave && (
                                <button className="it" onClick={() => (close(), emissao.consultar(r.id))}>
                                  <ArrowsClockwise className="ic" />
                                  Consultar na SEFAZ
                                </button>
                              )}
                              {!r.editavel && (
                                <button className="it" onClick={() => (close(), baixarXML(r))} aria-disabled={baixando || undefined}>
                                  <DownloadSimple className="ic" />
                                  Baixar XML
                                </button>
                              )}
                              {can("fiscal.notas.criar") && (
                                <button className="it" disabled={r.devolucao_vinculada} title={r.devolucao_vinculada ? dicaDuplicarDevolucao : undefined} aria-describedby={r.devolucao_vinculada ? `duplicar-motivo-${r.id}` : undefined} onClick={() => (close(), duplicar(r.id))}>
                                  <Copy className="ic" />
                                  Duplicar {M.nome}
                                  {r.devolucao_vinculada && <Motivo id={`duplicar-motivo-${r.id}`}>{dicaDuplicarDevolucao}</Motivo>}
                                </button>
                              )}
                              <FinanceiroNota modelo={modelo} id={r.id} />
                              {r.status === "autorizada" && can("fiscal.notas.cancelar") && (
                                <button className="it" onClick={() => (close(), setCancelando({ id: r.id, numero: r.numero }))} data-testid={`cancelar-${r.numero}`}>
                                  <Prohibit className="ic" />
                                  Cancelar {M.nome}
                                </button>
                              )}
                              {modelo === 55 && r.status === "autorizada" && can("fiscal.notas.emitir") && (
                                <button className="it" onClick={() => (close(), setCorrigindo({ id: r.id, numero: r.numero }))}>
                                  <Envelope className="ic" />
                                  Carta de correção
                                </button>
                              )}
                              {can("fiscal.notas.excluir") && (
                                <button className="it" style={{ color: r.editavel ? "var(--danger)" : undefined }} disabled={!r.editavel} onClick={() => (close(), excluir([r.id]))}>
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
          </TabelaResponsiva>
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
      {emissao.painel}
      <CancelarModal modelo={modelo} nota={cancelando} onClose={() => setCancelando(null)} onFeito={() => emissao.invalidar(cancelando?.id)} />
      <CartaModal nota={corrigindo} onClose={() => setCorrigindo(null)} onFeito={() => (emissao.invalidar(corrigindo?.id), qc.invalidateQueries({ queryKey: ["fiscal-cartas"] }))} />
      <EmailModal modelo={modelo} nota={enviando} onClose={() => setEnviando(null)} onFeito={() => emissao.invalidar(enviando?.id)} />
      <InutilizarModal key={lojaId} modelo={modelo} lojaId={lojaId} somenteHistorico={somenteHistorico} open={lojaInutilizacao === lojaId && inutilizacaoPronta} onClose={() => setLojaInutilizacao(undefined)} onFeito={() => emissao.invalidar()} />
      <CartasModal open={cartas} onClose={() => setCartas(false)} />
      <ResultadoLote resultados={lote} onClose={() => setLote(null)} />
      {pacote.janela}
      {node}
    </>
  );
}

// ---------- Visualizar ----------

/** FIS-02: o que a explicação da rejeição diz sobre emitir de novo sem mudar nada. */
const REPETIR_REJEICAO: Record<string, string> = {
  nao: "Não: a SEFAZ rejeitará novamente. Corrija antes.",
  consultar: "Não emita novamente: consulte antes a situação da nota na SEFAZ.",
  sim: "Sim: a causa é temporária; é possível tentar novamente.",
};

// NF-e no servidor reserva (svc-55): o selo da lista ao lado da situação.
const SELO_CONTINGENCIA: Record<string, string> = { svc: "servidor reserva", substituida: "substituída", duplicada: "duplicada" };

/** Ações do histórico da nota em texto; o motivo da SEFAZ acompanha quando existe. */
function rotuloEvento(acao: string, nome: string, dados: unknown) {
  const d = (dados ?? {}) as { motivo?: string; sequencia?: number; destino?: string; protocolo?: string; autorizador?: string; justificativa?: string };
  const m = d.motivo ? `: ${d.motivo}` : "";
  const mapa: Record<string, string> = {
    criada: `A ${nome} foi criada e registrada no sistema`,
    importada: "Nota importada de XML",
    atualizada: "Rascunho atualizado",
    duplicada: "Criada por duplicação",
    excluida: "Rascunho excluído",
    enviada_sefaz: "Enviada à SEFAZ",
    contingencia_svc: `Emitida pelo servidor reserva ${d.autorizador ?? "SVC"}${d.justificativa ? `: ${d.justificativa}` : ""}`,
    substituida_por_contingencia: "Substituída por outra nota em contingência: consultar e conciliar",
    contingencia_de_tentativa_normal: "Criada em contingência para substituir a tentativa sem resposta",
    autorizada_apos_substituicao: "Autorizada pela SEFAZ depois de substituída",
    conciliacao_ausencia_confirmada: "A SEFAZ confirmou que não recebeu esta tentativa",
    chave_divergente: "A SEFAZ já tem esta numeração com outra chave: aguardando conciliação",
    conciliada_desistida: "Conciliada: nota abandonada, a outra chave precisa ser cancelada",
    autorizada: `Autorizada pela SEFAZ${d.protocolo ? ` (protocolo ${d.protocolo})` : ""}`,
    rejeitada: `Rejeitada${m}`,
    denegada: `Uso denegado pela SEFAZ${m}`,
    cancelada: "Cancelada",
    cancelamento_confirmado: "Cancelamento confirmado pela consulta à SEFAZ",
    cancelamento_recusado: `Cancelamento recusado pela SEFAZ${m}`,
    carta_correcao: `Carta de correção ${d.sequencia ?? ""} registrada`.replace("  ", " "),
    carta_correcao_recusada: "Carta de correção recusada pela SEFAZ",
    vinculo_pagamento: `Vínculo de pagamento ${d.sequencia ?? ""} registrado`.replace("  ", " "),
    vinculo_pagamento_recusado: `Vínculo de pagamento recusado pela SEFAZ${m}`,
    vinculo_pagamento_cancelado: `Vínculo de pagamento ${d.sequencia ?? ""} cancelado`.replace("  ", " "),
    vinculo_pagamento_cancelado_recusado: `Cancelamento do vínculo de pagamento recusado pela SEFAZ${m}`,
    vinculo_pagamento_conferido: "Vínculo de pagamento conferido com a SEFAZ",
    vinculo_pagamento_liberado: "Vínculo de pagamento não consta na SEFAZ (liberado para novo envio)",
    enviada_por_email: `Enviada por e-mail${d.destino ? ` para ${d.destino}` : ""}`,
  };
  if (mapa[acao]) return mapa[acao];
  if (acao.startsWith("falha_")) return `Falha na comunicação com a SEFAZ (${acao.slice(6)})${m}`;
  return acao;
}

type Aba = "destinatario" | "produtos" | "transporte" | "detalhes" | "envios" | "historico";
const FRETE_NOME: Record<number, string> = { 0: "Remetente (CIF)", 1: "Destinatário (FOB)", 2: "Terceiros", 3: "Próprio do remetente", 4: "Próprio do destinatário", 9: "Sem ocorrência de transporte" };

/** Endereço em duas linhas, do destinatário e dos locais de retirada e de entrega. */
function Endereco({ e }: { e: { logradouro?: string; numero?: string; complemento?: string; bairro?: string; cidade?: string; uf?: string; cep?: string } }) {
  return (
    <>
      {[e.logradouro, e.numero, e.complemento, e.bairro].filter(Boolean).join(", ") || "—"}
      <br />
      {[e.cidade, e.uf, e.cep].filter(Boolean).join(" · ")}
    </>
  );
}

export function NotaVer({ modelo, id }: { modelo: Modelo; id: string }) {
  const fmt = useFormatosGerais();
  const [copiarComAviso] = useCopiar();
  const M = MODELO[modelo];
  const can = useCan();
  const podeImp = usePodeImprimir()("fiscal.notas");
  const podeEnviarEmail = can("fiscal.notas.emitir|fiscal.notas.editar"); // SEG-45: o envio por e-mail exige emitir ou editar notas (o service confere o mesmo)
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const { baixar, baixando } = useBaixarArquivo();
  const { confirm, node } = useConfirm();
  const [aba, setAba] = useState<Aba>("produtos");
  const nota = useQuery({ queryKey: ["fiscal-nota", modelo, id], queryFn: () => api.call(api.client.GET(`${M.api}/{id}` as "/fiscal/nfe/{id}", { params: { path: { id } } })) });
  const eventos = useQuery({ queryKey: ["fiscal-nota-eventos", modelo, id], queryFn: () => api.call(api.client.GET(`${M.api}/{id}/eventos` as "/fiscal/nfe/{id}/eventos", { params: { path: { id } } })) });
  const envios = useQuery({ queryKey: ["fiscal-nota-envios", modelo, id], queryFn: () => api.call(api.client.GET(`${M.api}/{id}/envios` as "/fiscal/nfe/{id}/envios", { params: { path: { id } } })) });
  const emissao = useEmissao(modelo);
  const [emitindo, setEmitindo] = useState(false);
  const [cancelando, setCancelando] = useState(false);
  const [regularizando, setRegularizando] = useState(false);
  const [substituindo, setSubstituindo] = useState(false);
  const [corrigindo, setCorrigindo] = useState(false);
  const [vinculando, setVinculando] = useState(false);
  const [conciliando, setConciliando] = useState<{ id: string; numero: number; chave_sefaz: string; denegada: boolean } | null>(null);
  const [enviando, setEnviando] = useState(false);
  const n = nota.data;
  const configFiscal = useConfigFiscal(n?.loja_id);
  // X-37: com a chave desligada a entrada só aparece se a nota já tem vínculo enviado (para conferir ou cancelar, sem criar novos).
  const vinculosNota = useQuery({
    queryKey: ["fiscal-nota-vinculos", modelo, id],
    enabled: n?.status === "autorizada" && can("fiscal.notas.emitir"),
    queryFn: () => api.call(api.client.GET(`${M.api}/{id}/vinculos-pagamento` as "/fiscal/nfe/{id}/vinculos-pagamento", { params: { path: { id } } })),
  });
  const vinculoLigado = configFiscal.data?.vincular_pagamento === true;
  const temVinculo = (vinculosNota.data ?? []).length > 0;
  const prazoSubstituicao = n?.prazo_cancelamento_substituicao;
  const dentroPrazoSubstituicao = !!prazoSubstituicao && Date.parse(prazoSubstituicao) > Date.now();
  const candidatas = useQuery({
    queryKey: ["fiscal-notas", "substitutas", id, n?.loja_id, "elegibilidade"],
    enabled: modelo === 65 && dentroPrazoSubstituicao && !!n?.pedido_id && !n.contingencia_substituta_id && can("fiscal.notas.cancelar"),
    queryFn: () => api.call(api.client.GET("/fiscal/nfce", {
      params: { query: { loja_id: n!.loja_id, substituta_de: id, per_page: 1 } },
    })),
  });
  const podeSubstituir = dentroPrazoSubstituicao && (n?.contingencia_substituta_id || !!candidatas.data?.items?.length);
  if (nota.isLoading) return <Spinner />;
  // UX-27: a nota não carregou (rede, 500); sem isto a tela dizia «Nota não encontrada», como se tivesse sido excluída.
  if (erroDoDetalhe(nota)) return <ErroCarregar q={nota} oque={`${M.artigo} ${M.nome}`} />;
  if (!n) return <Empty title="Nota não encontrada" text="Ela pode ter sido excluída." action={<Link to={M.rota} className="btn">Voltar</Link>} />;
  const emitida = n.status === "autorizada" || n.status === "cancelada";
  const abrirConciliar = () => n.divergencia && setConciliando({ id, numero: n.numero, chave_sefaz: n.divergencia.chave_sefaz, denegada: n.divergencia.denegada });
  const emitir = async () => {
    setEmitindo(true);
    await emissao.emitir(id);
    setEmitindo(false);
  };
  const semLink = () => toast("Esta nota não tem link ativo. Gere um novo link antes de enviar.", "erro"); // LINK-01
  const whatsapp = () => (n.link ? abrirWhatsApp(linkWhatsApp(undefined, `${M.nome} nº ${n.numero}: ${n.link}`), avisoPopupBloqueado(toast)) : semLink());
  const copiarLink = () => (n.link ? copiarComAviso(n.link, { ok: "Link do DANFE copiado", falha: "Não foi possível copiar o link." }) : semLink());
  const d = n.destinatario;
  const cadastro = n.destinatario_papel && { cliente: "clientes", fornecedor: "fornecedores", transportadora: "transportadoras" }[n.destinatario_papel];
  const t = n.totais;
  const editar = () => (n.editavel ? nav({ to: `${M.rota}/$id/editar`, params: { id } }) : toast(JA_EMITIDA, "erro"));
  const duplicar = async () => {
    try {
      const c = await api.call(api.client.POST(`${M.api}/{id}/duplicar` as "/fiscal/nfe/{id}/duplicar", { params: { path: { id } } }));
      qc.invalidateQueries({ queryKey: ["fiscal-notas"] });
      toast(`Rascunho nº ${c.numero} criado`);
      nav({ to: `${M.rota}/$id/editar`, params: { id: c.id } });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível duplicar."), "erro");
    }
  };
  const excluir = async () => {
    if (!(await confirm("Excluir o rascunho?", "Esta ação não pode ser desfeita.", "Excluir", true))) return;
    try {
      await api.call(api.client.POST(`${M.api}/excluir` as "/fiscal/nfe/excluir", { body: { ids: [id] } }));
      qc.invalidateQueries({ queryKey: ["fiscal-notas"] });
      toast("Rascunho excluído");
      nav({ to: M.rota });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    }
  };
  const baixarXML = () => baixar(`${M.api}/${id}/xml`, { falha: "Não foi possível baixar o XML." });
  const baixarPDF = () => baixar(`${M.api}/${id}/danfe/pdf`, { falha: "Não foi possível baixar o PDF." });
  const impostos = [
    ["Total bruto dos produtos", t.produtos],
    ["Base de cálculo do ICMS", t.base_icms],
    ["Total do ICMS", t.icms],
    ["Base do ICMS ST", t.base_st],
    ["Total do ICMS ST", t.st],
    ["Total de IPI", t.ipi],
    ["Total de PIS", t.pis],
    ["Total de COFINS", t.cofins],
    ["Frete", t.frete],
    ["Seguro", t.seguro],
    ["Desconto", t.desconto],
    ["Outras despesas", t.outras],
  ];
  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to={M.rota} className="back">
              <ArrowLeft className="ic sm" /> {M.titulo}
            </Link>
          </div>
          <h1>
            {M.nome} nº {n.numero} <Selo s={n.forma_emissao === 9 && n.status === "rascunho" ? { nome: "Em conting\u00eancia", cor: "amarelo" } : seloNota(n)} />
            {n.simulado && <span className="pill-t">simulação</span>}
            {n.servidor_reserva && <span className="pill-t">{n.servidor_reserva.autorizador}</span>}
          </h1>
          <small className="muted">
            Criada em {dataHoraBR(n.criado_em)} por {n.criado_por || "—"}
          </small>
        </div>
        <div className="actions">
          <FinanceiroNota modelo={modelo} id={id} />
          <AgendarRetorno tipo="tarefa" origemTipo="nota" origemId={id} className="btn ghost" titulo={`Tarefa sobre a ${M.nome} nº ${n.numero}`} />
          {n.editavel && can("fiscal.notas.emitir") && (
            <button className="btn" onClick={() => emissao.conferir(id)} data-testid="conferir-nota">
              <CheckCircle className="ic" />
              Conferir
            </button>
          )}
          {n.editavel && can("fiscal.notas.emitir") && (
            <button className="btn primary" onClick={emitir} disabled={emitindo || n.transmitindo} data-testid="emitir-nota">
              <PaperPlaneTilt className="ic" />
              {emitindo || n.transmitindo ? "Enviando à SEFAZ…" : n.status === "rejeitada" ? "Emitir novamente" : "Emitir"}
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
                {can("fiscal.notas.editar") && (
                  <button className="it" onClick={() => (close(), editar())} data-testid="editar-nota">
                    <PencilSimple className="ic" />
                    Editar {M.nome}
                  </button>
                )}
                {can("fiscal.notas.criar") && (
                  <button className="it" disabled={Boolean(n.devolucao_venda_id || n.devolucao_compra_id)} title={n.devolucao_venda_id || n.devolucao_compra_id ? dicaDuplicarDevolucao : undefined} aria-describedby={n.devolucao_venda_id || n.devolucao_compra_id ? "duplicar-motivo" : undefined} onClick={() => (close(), duplicar())}>
                    <Copy className="ic" />
                    Duplicar {M.nome}
                    {(n.devolucao_venda_id || n.devolucao_compra_id) && <Motivo id="duplicar-motivo">{dicaDuplicarDevolucao}</Motivo>}
                  </button>
                )}
                <div className="sep" />
                {n.chave && (
                  <button className="it" onClick={() => (close(), emissao.consultar(id))} data-testid="consultar-sefaz">
                    <ArrowsClockwise className="ic" />
                    Consultar na SEFAZ
                  </button>
                )}
                {n.divergencia && can("fiscal.notas.emitir") && (
                  <button className="it" onClick={() => (close(), abrirConciliar())} data-testid="menu-conciliar">
                    <ArrowsClockwise className="ic" />
                    Conciliar chave
                  </button>
                )}
                {n.status === "autorizada" && can("fiscal.notas.cancelar") && (
                  <button className="it" disabled={!n.cancelavel} onClick={() => (close(), setCancelando(true))} data-testid="cancelar-nota">
                    <Prohibit className="ic" />
                    Cancelar {M.nome}
                  </button>
                )}
                {n.status === "autorizada" && !n.cancelavel && n.regularizavel && can("fiscal.notas.criar") && (
                  <button className="it" onClick={() => (close(), setRegularizando(true))} data-testid="regularizar-nota">
                    <Prohibit className="ic" />
                    Regularizar estoque
                  </button>
                )}
                {podeSubstituir && can("fiscal.notas.cancelar") && (
                  <button className="it" onClick={() => (close(), setSubstituindo(true))} data-testid="cancelar-por-substituicao">
                    <Prohibit className="ic" />
                    Cancelar por substituição
                  </button>
                )}
                {modelo === 55 && n.status === "autorizada" && can("fiscal.notas.emitir") && (
                  <button className="it" disabled={!n.corrigivel} onClick={() => (close(), setCorrigindo(true))} data-testid="carta-correcao">
                    <Envelope className="ic" />
                    Carta de correção
                  </button>
                )}
                {n.status === "autorizada" && (vinculoLigado || temVinculo) && can("fiscal.notas.emitir") && (
                  <button className="it" onClick={() => (close(), setVinculando(true))} data-testid="vinculo-pagamento">
                    <LinkSimple className="ic" />
                    Vínculo de pagamento
                  </button>
                )}
                {/* UX-27: sem isto a entrada «Vínculo de pagamento» (chave desligada) ou «Cancelar por substituição» sumia calada */}
                {n.status === "autorizada" && !vinculoLigado && can("fiscal.notas.emitir") && <ErroApoio consultas={[[configFiscal, OQUE.configFiscal], [vinculosNota, OQUE.vinculosPagamento]]} />}
                {dentroPrazoSubstituicao && !n.contingencia_substituta_id && can("fiscal.notas.cancelar") && <ErroOpcoes q={candidatas} oque="as notas substitutas" />}
                {can("fiscal.notas.excluir") && n.editavel && (
                  <button className="it" style={{ color: "var(--danger)" }} onClick={() => (close(), excluir())}>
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
                {podeEnviarEmail && (
                  <button className="it" disabled={!emitida} onClick={() => (close(), setEnviando(true))} data-testid="enviar-email">
                    <Envelope className="ic" />
                    Por e-mail
                  </button>
                )}
                <button className="it" disabled={!emitida} onClick={() => (close(), whatsapp())}>
                  <WhatsappLogo className="ic" />
                  Por WhatsApp
                </button>
                <button className="it" disabled={!emitida} onClick={() => (close(), copiarLink())} data-testid="copiar-link">
                  <LinkSimple className="ic" />
                  Copiar link do DANFE
                </button>
                <div className="sep" />
                {podeImp && (
                  <button className="it" onClick={() => (close(), imprimirDanfe(modelo, [id], avisoPopupBloqueado(toast)))} data-testid="imprimir-danfe">
                    <Printer className="ic" />
                    Imprimir DANFE
                  </button>
                )}
                {podeImp && (
                  <button className="it" disabled={baixando} onClick={() => (close(), baixarPDF())}>
                    <DownloadSimple className="ic" />
                    Baixar PDF
                  </button>
                )}
                <button className="it" disabled={n.editavel || baixando} onClick={() => (close(), baixarXML())}>
                  <DownloadSimple className="ic" />
                  Baixar XML
                </button>
              </>
            )}
          </Popover>
        </div>
      </div>
      {n.status === "rejeitada" && (
        <div className="note warn fis-aviso reveal" style={{ marginBottom: 14 }} data-testid="aviso-rejeitada">
          <b>Rejeitada: a nota não foi autorizada</b>
          <span className="fis-rejeitada-original" data-testid="rejeitada-original">
            {n.cstat ? <b>{n.cstat} · </b> : null}
            {n.motivo || "A SEFAZ recusou a nota."}
          </span>
          {n.rejeicao && (
            <dl className="fis-rejeicao" data-testid="rejeitada-explicacao">
              <div><dt>Ocorrência</dt><dd>{n.rejeicao.causa}</dd></div>
              <div><dt>Correção</dt><dd>{n.rejeicao.correcao}</dd></div>
              <div>
                <dt>Tentar novamente sem alterações?</dt>
                <dd>{REPETIR_REJEICAO[n.rejeicao.repetir]}</dd>
              </div>
              <small className="muted">Fonte: {n.rejeicao.fonte}</small>
            </dl>
          )}
          {n.rejeicao?.repetir === "consultar" ? (
            <small>Antes de emitir novamente, consulte a situação da nota na SEFAZ: ela pode já estar registrada.</small>
          ) : (
            <small>Corrija o que foi apontado (Editar) e emita novamente. O número é o mesmo.</small>
          )}
        </div>
      )}
      {n.forma_emissao === 9 && n.status === "rascunho" && (
        <div className="note warn fis-aviso reveal" role="status"><b>{"EMITIDA EM CONTING\u00caNCIA"}</b><span>{"Transmita em at\u00e9 24 horas. A fila de pendentes fica na lista de NFC-e."}</span></div>
      )}
      <AvisoServidorReserva n={n} />
      {n.status === "autorizada" && n.com_alerta && (
        <div className="note warn fis-aviso reveal" style={{ marginBottom: 14 }} role="status" data-testid="aviso-alerta-sefaz">
          <b>Autorizada com alerta da SEFAZ</b>
          <span>A nota foi autorizada e é válida, mas a SEFAZ registrou {n.alertas_sefaz.length === 1 ? "um aviso" : "avisos"} para conferir:</span>
          {n.alertas_sefaz.length > 0 ? (
            <ul>
              {n.alertas_sefaz.map((a, i) => (
                <li key={i} style={{ overflowWrap: "anywhere" }}>
                  {a}
                </li>
              ))}
            </ul>
          ) : (
            <span style={{ overflowWrap: "anywhere" }}>{n.motivo}</span>
          )}
          <small>Se o aviso for do destinatário, confira o cadastro do cliente com o contador.</small>
        </div>
      )}
      {n.alerta && (
        <div className="note warn fis-aviso reveal" style={{ marginBottom: 14 }} role="alert" data-testid="aviso-duplicidade">
          <b>{modelo === 55 ? "Duas NF-e autorizadas para a mesma operação" : "Duas NFC-e autorizadas para a mesma venda"}</b>
          <span>{n.alerta}</span>
        </div>
      )}
      {n.divergencia && (
        <div className="note warn fis-aviso reveal" style={{ marginBottom: 14 }} role="alert" data-testid="aviso-divergencia">
          <b>A SEFAZ já tem esta numeração com outra chave</b>
          <span style={{ overflowWrap: "anywhere" }}>
            A SEFAZ {n.divergencia.denegada ? "denegou" : "autorizou"} a chave <span className="mono">{n.divergencia.chave_sefaz}</span>, diferente do documento armazenado aqui. A consulta não resolve: é necessário conciliar. Não emita novamente antes disso.
          </span>
          {can("fiscal.notas.emitir") && (
            <div>
              <button className="btn primary" onClick={abrirConciliar} data-testid="conciliar-nota">
                <ArrowsClockwise className="ic" />
                Conciliar
              </button>
            </div>
          )}
        </div>
      )}
      {n.emissao_incerta && n.forma_emissao !== 9 && !n.divergencia && (
        <div className="note warn fis-aviso reveal" style={{ marginBottom: 14 }} data-testid="aviso-incerta">
          <b>{modelo === 55 && n.contingencia_substituta_id ? "Tentativa normal substituída: conciliação pendente" : "O último envio não teve resposta confirmada"}</b>
          <span>
            {modelo === 55 && n.contingencia_substituta_id
              ? "Consulte quando a SEFAZ voltar a responder: se esta nota tiver sido autorizada, haverá duas e uma precisará ser cancelada."
              : "Consulte a SEFAZ antes de emitir novamente: se a nota já foi recebida, a situação é atualizada aqui."}
          </span>
          {modelo === 55 && n.contingencia_substituta_id && (
            <span>
              <Link to="/fiscal/nfe/$id" params={{ id: n.contingencia_substituta_id }}>Ver a nota que a substituiu</Link>
            </span>
          )}
          <div style={{ display: "flex", flexWrap: "wrap", gap: 8 }}>
            <button className="btn" onClick={() => emissao.consultar(id)}>
              <ArrowsClockwise className="ic" />
              Consultar na SEFAZ
            </button>
            {n.servidor_reserva && can("fiscal.notas.emitir") && (
              <button className="btn" onClick={emitir} disabled={emitindo || n.transmitindo} data-testid="reenviar-servidor-reserva">
                <PaperPlaneTilt className="ic" />
                {emitindo || n.transmitindo ? "Enviando…" : "Reenviar ao servidor reserva"}
              </button>
            )}
          </div>
        </div>
      )}
      <OfertaServidorReserva
        n={n}
        onEmitida={(novo) => {
          emissao.invalidar(id);
          if (novo !== id) nav({ to: "/fiscal/nfe/$id", params: { id: novo } });
        }}
      />
      {n.status === "autorizada" && n.simulado && (
        <div className="note warn fis-aviso reveal" style={{ marginBottom: 14 }}>
          <b>Nota simulada</b>
          <span>Emitida pelo emissor de demonstração: nada foi enviado à SEFAZ e o documento não tem valor fiscal.</span>
        </div>
      )}
      {n.editavel && n.avisos.length > 0 && (
        <div className="note warn fis-aviso reveal" style={{ marginBottom: 14 }}>
          <b>Antes de emitir</b>
          <ul>
            {n.avisos.map((a, i) => (
              <li key={i}>{a}</li>
            ))}
          </ul>
        </div>
      )}
      {n.editavel && (n.informativos ?? []).length > 0 && (
        <div className="note fis-aviso reveal" role="status" style={{ marginBottom: 14 }}>
          <b>Para saber</b>
          <ul>
            {(n.informativos ?? []).map((a, i) => (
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
                  {M.nome} Nº {n.numero} · série {n.serie}
                </small>
                <b>{dataHoraBR(n.emissao)}</b>
              </div>
            </div>
            <div className="valor num">
              <sup>R$</sup>
              {virgula(t.total)}
            </div>
            <dl className="kv-l" style={{ marginTop: 12 }}>
              <dt>Situação</dt>
              <dd>{n.forma_emissao === 9 && n.status === "rascunho" ? "Em conting\u00eancia" : seloNota(n).nome}</dd>
              <dt>Destinatário</dt>
              <dd>{d?.nome || "Consumidor não identificado"}</dd>
              {n.devolucao_venda_id && can("vendas.devolucoes.ver") && (
                <><dt>Origem</dt><dd><Link to="/vendas/devolucoes" search={{ devolucao: n.devolucao_venda_id } as never}>Ver devolução de venda</Link></dd></>
              )}
              {n.compra_da_devolucao_id && can("estoque.compras.ver") && (
                <><dt>Origem</dt><dd><Link to="/estoque/compras-produtos" search={{ compra: n.compra_da_devolucao_id, devolucao: n.devolucao_compra_id } as never}>Ver devolução ao fornecedor</Link></dd></>
              )}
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
              <dt>Operação</dt>
              <dd>{n.tipo_operacao === 1 ? "Saída" : "Entrada"}</dd>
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
          <TarefasDaConta origemTipo="nota" origemId={id} />
          <Tabs
            className="reveal"
            value={aba}
            onChange={setAba}
            items={[
              { value: "destinatario", label: "Destinatário" },
              { value: "produtos", label: "Produtos", count: n.itens.length },
              { value: "transporte", label: "Transporte" },
              { value: "detalhes", label: "Detalhes" },
              { value: "envios", label: "Envios" },
              { value: "historico", label: "Histórico" },
            ]}
          />
          <div className="ped-card" style={{ marginTop: 12 }}>
            {aba === "destinatario" &&
              (d ? (
                <>
                  <h3 style={{ margin: "0 0 4px" }}>{d.nome}</h3>
                  {cadastro && d.pessoa_id && can(`cadastros.${cadastro}.ver`) && (
                    <p style={{ margin: "0 0 10px" }}>
                      <Link to={`/cadastros/${cadastro}/${d.pessoa_id}` as "/cadastros/clientes/$id"} className="btn" data-testid="ver-cadastro">
                        Ver cadastro
                      </Link>
                    </p>
                  )}
                  <dl className="kv-l">
                    <dt>CPF/CNPJ</dt>
                    <dd>{formatDoc(d.documento) || "—"}</dd>
                    <dt>Contribuinte</dt>
                    <dd>{d.indicador_ie === 1 ? "Contribuinte ICMS" : d.indicador_ie === 2 ? "Contribuinte isento" : "Não contribuinte"}</dd>
                    <dt>Inscrição estadual</dt>
                    <dd>{d.ie || "—"}</dd>
                    <dt>Telefone</dt>
                    <dd>{d.telefone || "—"}</dd>
                    <dt>E-mail</dt>
                    <dd>{d.email || "—"}</dd>
                    <dt>Endereço</dt>
                    <dd>
                      <Endereco e={d} />
                    </dd>
                  </dl>
                </>
              ) : (
                <p className="muted">Consumidor não identificado.</p>
              ))}
            {aba === "destinatario" &&
              ([["Local de retirada", n.retirada], ["Local de entrega", n.entrega]] as const).map(([titulo, l]) => l && (
                <section key={titulo} aria-label={titulo} style={{ marginTop: 14 }}>
                  <h4 style={{ margin: "0 0 4px" }}>{titulo}</h4>
                  <dl className="kv-l">
                    <dt>Nome</dt>
                    <dd>{l.nome || "—"}</dd>
                    <dt>CPF/CNPJ</dt>
                    <dd>{formatDoc(l.documento) || "—"}</dd>
                    <dt>Inscrição estadual</dt>
                    <dd>{l.ie || "—"}</dd>
                    <dt>Telefone</dt>
                    <dd>{l.telefone || "—"}</dd>
                    <dt>E-mail</dt>
                    <dd>{l.email || "—"}</dd>
                    <dt>Endereço</dt>
                    <dd>
                      <Endereco e={l} />
                    </dd>
                  </dl>
                </section>
              ))}
            {aba === "produtos" && (
              <ul className="lp-lista" aria-label="Itens da nota">
                {n.itens.map((it) => (
                  <LinhaProduto
                    key={it.ordem}
                    foto={it.foto_id}
                    nome={it.descricao}
                    secundaria={juntar(`Cód. ${it.codigo || "—"}`, `CFOP ${it.cfop}`, `NCM ${it.ncm || "—"}`, it.grupo_nome || "Sem grupo de tributação", `ICMS ${it.impostos.icms.situacao}`, num(it.impostos.icms.valor) > 0 && brl(it.impostos.icms.valor))}
                    colunas={[
                      { titulo: "Quantidade", valor: comUnidade(fmt.qtd(it.quantidade), it.unidade) },
                      { titulo: "Preço", valor: fmt.valorUnit(it.valor_unit) },
                      { titulo: "Total", valor: brl(it.subtotal) },
                    ]}
                  />
                ))}
              </ul>
            )}
            {aba === "transporte" && (
              <dl className="kv-l">
                <dt>Frete</dt>
                <dd>{FRETE_NOME[n.transporte.modalidade]}</dd>
                {n.transporte.nome && (
                  <>
                    <dt>Transportadora</dt>
                    <dd>{n.transporte.nome}</dd>
                  </>
                )}
                <dt>Volumes</dt>
                <dd>{n.transporte.volume.quantidade || "—"}</dd>
                <dt>Espécie</dt>
                <dd>{n.transporte.volume.especie || "—"}</dd>
                <dt>Peso líquido</dt>
                <dd>{pesoTela(n.transporte.volume.peso_liquido) || "—"}</dd>
                <dt>Peso bruto</dt>
                <dd>{pesoTela(n.transporte.volume.peso_bruto) || "—"}</dd>
              </dl>
            )}
            {aba === "detalhes" && (
              <>
                <dl className="kv-l">
                  <dt>Modelo e série</dt>
                  <dd>
                    {n.modelo} · {n.serie}
                  </dd>
                  <dt>Natureza da operação</dt>
                  <dd>{n.natureza_nome || "—"}</dd>
                  <dt>Finalidade</dt>
                  <dd>{["", "NF-e normal", "Complementar", "Ajuste", "Devolução"][n.finalidade]}</dd>
                  <dt>Consumidor final</dt>
                  <dd>{n.consumidor_final ? "Sim" : "Não"}</dd>
                  <dt>Chave de acesso</dt>
                  <dd className="mono" style={{ wordBreak: "break-all" }}>{n.chave || "Ainda não emitida"}</dd>
                  <dt>Protocolo de autorização</dt>
                  <dd className="mono">{n.protocolo || "—"}</dd>
                  {n.verificacao_xml && <>
                    <dt>Assinatura do XML</dt>
                    <dd><SeloAssinaturaXML verificacao={n.verificacao_xml} motivo /></dd>
                  </>}
                  <dt>Retorno da SEFAZ</dt>
                  <dd>{n.cstat ? `${n.cstat} — ${n.motivo}` : "—"}</dd>
                  {n.status === "autorizada" && n.prazo_cancelamento && (
                    <>
                      <dt>Cancelamento até</dt>
                      <dd>{dataHoraBR(n.prazo_cancelamento)}</dd>
                    </>
                  )}
                  {n.status === "autorizada" && !n.cancelavel && n.prazo_regularizacao && (
                    <>
                      <dt>Regularizar estoque até</dt>
                      <dd data-testid="prazo-regularizacao">{dataHoraBR(n.prazo_regularizacao).slice(0, 10)}</dd>
                    </>
                  )}
                  {n.link && emitida && (
                    <>
                      <dt>Link público do DANFE</dt>
                      <dd className="mono" style={{ wordBreak: "break-all" }} data-testid="link-danfe">
                        {n.link}
                      </dd>
                    </>
                  )}
                </dl>
                {(emitida || n.status === "denegada") && (
                  <LinkPublico tipo={modelo === 55 ? "nfe" : "nfce"} id={id} pode={can("fiscal.notas.emitir|fiscal.notas.editar")} aoMudar={() => void qc.invalidateQueries({ queryKey: ["fiscal-nota", modelo, id] })} />
                )}
                <h4 style={{ margin: "16px 0 6px" }}>Totais de impostos</h4>
                <dl className="kv-l fis-imp">
                  {impostos.map(([k, v]) => (
                    <div key={k} style={{ display: "contents" }}>
                      <dt>{k}</dt>
                      <dd>{brl(v)}</dd>
                    </div>
                  ))}
                  <dt>Tributos aproximados</dt>
                  <dd>{brl(t.tributos)}</dd>
                  <dt>
                    <b>Total da {M.nome}</b>
                  </dt>
                  <dd>
                    <b>{brl(t.total)}</b>
                  </dd>
                </dl>
                {n.info_complementar && (
                  <>
                    <h4 style={{ margin: "16px 0 6px" }}>Informações complementares</h4>
                    <p style={{ whiteSpace: "pre-wrap", margin: 0, color: "var(--text-2)" }}>{n.info_complementar}</p>
                  </>
                )}
              </>
            )}
            {aba === "envios" && (estadoDaLista(envios, false) === "erro" ? (
              <ErroCarregar q={envios} oque="os envios" />
            ) : (
              <ListaEnvios
                vazioTitulo="Ainda não há envios"
                vazioTexto={`O histórico de mensagens enviadas desta ${M.nome} aparece aqui.`}
                itens={(envios.data ?? []).map((e) => ({
                  id: e.id,
                  texto: `${e.status === "enviado" ? "E-mail enviado" : "Falha no envio"} para ${e.destino}${e.anexos.length > 0 ? ` com ${e.anexos.join(" e ")}` : ""}${e.erro ? `: ${e.erro}` : ""}`,
                  meta: e.ator_nome,
                  criado_em: e.criado_em,
                }))}
              />
            ))}
            {aba === "historico" && estadoDaLista(eventos, false) === "erro" && <ErroCarregar q={eventos} oque="o histórico" />}
            {aba === "historico" && (
              <ul className="timeline-v">
                {(eventos.data ?? []).map((e) => (
                  <li key={e.id}>
                    {rotuloEvento(e.acao, M.nome, e.dados)}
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
      <CancelarModal
        modelo={modelo}
        nota={cancelando || substituindo ? {
          id, numero: n.numero, prazo_cancelamento: n.prazo_cancelamento,
          substituicao: substituindo && n.prazo_cancelamento_substituicao ? {
            prazo: n.prazo_cancelamento_substituicao, lojaId: n.loja_id, vinculada: n.contingencia_substituta_id,
          } : undefined,
        } : null}
        onClose={() => { setCancelando(false); setSubstituindo(false); }}
        onFeito={() => emissao.invalidar(id)}
      />
      <RegularizarModal modelo={modelo} nota={regularizando ? { id, numero: n.numero, prazo_regularizacao: n.prazo_regularizacao } : null} onClose={() => setRegularizando(false)} onGerada={(novo) => nav({ to: "/fiscal/nfe/$id/editar", params: { id: novo } })} />
      {emissao.painel}
      <CartaModal nota={corrigindo ? { id, numero: n.numero } : null} onClose={() => setCorrigindo(false)} onFeito={() => emissao.invalidar(id)} />
      <VinculoPagamentoModal permitirNovo={vinculoLigado} modelo={modelo} nota={vinculando ? { id, numero: n.numero } : null} onClose={() => setVinculando(false)} onFeito={() => emissao.invalidar(id)} />
      <ConciliarModal modelo={modelo} nota={conciliando} onClose={() => setConciliando(null)} onFeito={() => emissao.invalidar(id)} />
      <EmailModal modelo={modelo} nota={enviando ? { id, numero: n.numero } : null} padrao={d?.email} onClose={() => setEnviando(false)} onFeito={() => emissao.invalidar(id)} />
      {node}
    </>
  );
}
