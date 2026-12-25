import { msgFixa, msgErroLocal, msgErroSimples, msgCampos, temErrosDeCampo } from "../../lib/erro";
import { useLinhasComId } from "../../lib/useLinhasComId";
import { RodapePaginacao } from "../../ui/Paginacao";
import { somaDias } from "../../lib/datas";
import { AgendarRetorno } from "../agenda/AgendarRetorno";
import { TarefasDaConta } from "../agenda/TarefasDaConta";
import { useConfigGerais } from "../../lib/gerais";
import { unitario, quantidadeEditavel } from "../itens/comum";
import { acaoConflitoDeEdicao, acaoDoConflito } from "../../lib/versao-edicao";
import { SeloAssinaturaXML } from "../../ui/SeloAssinaturaXML";
import { imprimirDocumento } from "../../lib/documentos";
import { ApiError, ehProblema, type Schemas } from "@nitrous/api-client";
import { ArrowLeft, ArrowUUpLeft, Package, PaperPlaneTilt, CreditCard, DownloadSimple, FileCode, MagnifyingGlass, PencilSimple, Plus, Printer, ShoppingCart, Trash, Wrench, X } from "@phosphor-icons/react";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { useSaidaSegura } from "../../lib/saida-segura";
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { brl, dataHoraBR, plural, contagem } from "../../lib/format";
import { api, useCan, useMe, usePodeImprimir } from "../../lib/session";
import { Anexos } from "../../ui/Anexos";
import { AprovacaoCaixa, PedirAlteracao } from "../../ui/AprovacaoCaixa";
import { Drawer, Field, Num, Popover, Select, Spinner, useConfirm, useToast, ThAcoes, Input } from "../../ui/ui";
import { useAvisarFalha } from "../../ui/useAvisarFalha";
import { gatilhoMais } from "../../ui/GatilhoMais";
import { ChipFiltro } from "../../ui/ChipFiltro";
import { ItemFiltro } from "../../ui/ItemFiltro";
import { ItensExportar } from "../../ui/ItensExportar";
import { useExportacao } from "../../ui/useExportacao";
import { urlExportacao, type FormatoExportacao } from "../../lib/urlExportacao";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, ErroOpcoes, erroDoDetalhe, opcoesFalharam } from "../../ui/ErroCarregar";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { CelulaAbrir } from "../../ui/LinkLinha";
import { TabelaResponsiva, type ColunaResponsiva } from "../../ui/ListaCartoes";
import { descontoTexto, ErroCondicoes, simularCondicao, useCondicoes } from "../financeiro/condicoes";
import { BuscaSelect } from "../itens/comum";
import { contaEmbalagem, embalagensDe, SeletorEmbalagem, useEmbalagens, type Embalagem } from "../itens/embalagens";
import { arquivoXMLLido, consumirPreviaCompraXML, guardarPreviaCompraXML, MSG_SEM_PREVIA } from "./compraXML";
import { DevolucaoCompraModal, DevolucoesDaCompra } from "./DevolucaoCompra";
import { EnviarPedidoModal, EnviosDoPedido, useEnviosPedido } from "./EnvioFornecedor";
import { ReceberCompraModal, RecebimentosDaCompra } from "./RecebimentoCompra";
import { PrevisaoDaCompra } from "./PrevisaoCompra";
import { SugestaoCompraModal } from "./SugestaoCompra";
import { CamposLote, loteVazio, type LoteCampos } from "./loteComum";
import { useIrParaErro } from "../../lib/ir-para-erro";
import { BuscaItem, CamposExtrasInputs, custoDoItem, dataBRd, EstoqueTabs, hoje, periodoDoMes, PeriodoPicker, SituacaoSelo, useSituacoes, VazioPeriodo, type Periodo } from "./comum";
import { linkSecao } from "../../lib/secao";
import { apiNum, arred, n2, numeroEntre, parseNum, qtd } from "../../lib/numeros";
import { ativosOuAtual, buscarFornecedores, buscarTransportadoras, useCentros, useCustoOculto, useLojas } from "../../lib/listas-apoio";
import { OCULTO, oculto } from "../../ui/Protegido";
import { CampoEscolhido } from "../../ui/CampoEscolhido";
import { OQUE } from "../../lib/nomes-apoio";
import { useDebouncedValor } from "../../lib/debounce";
import { useAtalhoSalvar } from "../../lib/atalhos";
import { useReiniciarAoTrocar } from "../../lib/useReiniciarAoTrocar";
import { radiosTeclado } from "../../ui/useAbasTeclado";
import { useCodigoGerente } from "../../ui/CodigoGerenteModal";
import { cabecalhoIdempotencia, useIntencao } from "../../lib/idempotencia";

export type RotaCompra = "compras-produtos" | "compras-servicos";
const PessoaForm = lazy(() => import("../cadastros/PessoaForm").then((m) => ({ default: m.PessoaForm })));

const TIPOC: Record<RotaCompra, { tipo: "produto" | "servico"; titulo: string; nome: string }> = {
  "compras-produtos": { tipo: "produto", titulo: "Compras de produtos", nome: "compra de produtos" },
  "compras-servicos": { tipo: "servico", titulo: "Compras de serviços", nome: "compra de serviços" },
};

// ---------------- Lista ----------------

const COLUNAS_COMPRAS: ColunaResponsiva[] = [
  { id: "0", label: "", prioridade: 1, papel: "selecao" },
  { id: "1", label: "Nº", prioridade: 1 },
  { id: "2", label: "Fornecedor", prioridade: 1 },
  { id: "3", label: "Data", prioridade: 2 },
  { id: "4", label: "Situação", prioridade: 1 },
  { id: "5", label: "Valor", prioridade: 1 },
  { id: "6", label: "NF-e", prioridade: 3 },
  { id: "7", label: "", prioridade: 1, papel: "acoes" },
];

export function ComprasLista({ rota, atrasadas = false }: { rota: RotaCompra; atrasadas?: boolean }) {
  const podeImp = usePodeImprimir()("estoque.compras");
  const cfg = TIPOC[rota];
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const nav = useNavigate();
  const { confirm, node } = useConfirm();
  const { comGerente: comGerenteSituacao, node: gerenteSituacao } = useCodigoGerente();
  const situacoes = useSituacoes();
  const centros = useCentros();
  const [periodo, setPeriodo] = useState<Periodo>(periodoDoMes());
  const [q, setQ] = useState("");
  const busca = useDebouncedValor(q, 250);
  const [sit, setSit] = useState("");
  const [cc, setCc] = useState("");
  const [soAtrasadas, setSoAtrasadas] = useState(atrasadas); // COM-04: entrega prevista vencida e mercadoria por chegar
  const [produto, setProduto] = useState<{ id: string; nome: string } | null>(null);
  const [loja, setLoja] = useState("");
  const lojas = useLojas();
  const exportacao = useExportacao();
  const [sel, setSel] = useState<string[]>([]);
  const [aberto, setAberto] = useState<string | null>(() => new URLSearchParams(window.location.search).get("compra"));
  // um aviso ou a fila de aprovações aberto com a lista já na tela troca a consulta sem remontar
  const { compra: pedida } = useSearch({ strict: false }) as { compra?: string };
  useEffect(() => {
    if (pedida) setAberto(pedida);
  }, [pedida]);
  const [devolvendo, setDevolvendo] = useState(false);
  const [enviandoPedido, setEnviandoPedido] = useState(false);
  const [recebendo, setRecebendo] = useState(false);
  const [sugerindo, setSugerindo] = useState(false);
  const xml = useRef<HTMLInputElement>(null);
  // o que a lista e o «Exportar» filtram; as atrasadas ignoram o período: a compra pode ter sido feita há meses
  const filtros = { q: busca || undefined, situacao_id: sit || undefined, centro_custo_id: cc || undefined, item_id: produto?.id, loja_id: loja || undefined, atrasadas: soAtrasadas || undefined, de: soAtrasadas ? undefined : periodo.de || undefined, ate: soAtrasadas ? undefined : periodo.ate || undefined };
  const exportar = (formato: FormatoExportacao) => exportacao.baixar(urlExportacao(rota, formato, null, filtros), { sucesso: "Arquivo exportado", falha: "Não foi possível exportar." });
  const lista = useQuery({
    queryKey: [rota, busca, sit, cc, produto?.id, loja, soAtrasadas, periodo.de, periodo.ate],
    queryFn: () => api.call(api.client.GET(`/${rota}` as "/compras-produtos", { params: { query: { ...filtros, per_page: 100 } } })),
    placeholderData: keepPreviousData,
  });
  // UX-24: sem a contagem, o atalho «Atrasadas» continua na tela (sem número) para o filtro não sumir
  const nAtrasadas = useQuery({
    queryKey: ["compras-atrasadas", rota],
    enabled: cfg.tipo === "produto",
    queryFn: () => api.call(api.client.GET("/compras-produtos/atrasadas/contagem", { params: { query: {} } })),
  });
  const det = useQuery({ queryKey: ["compra", aberto], enabled: !!aberto, queryFn: () => api.call(api.client.GET(`/${rota}/{id}` as "/compras-produtos/{id}", { params: { path: { id: aberto! } } })) });
  const compraAberta = det.data; // lida numa constante: o TypeScript mantém o estreitamento (`compraAberta &&`) dentro dos callbacks do JSX
  // erro-silencioso: só decide se o modal oferece «enviar de novo»; o histórico (EnviosDoPedido) avisa quando os envios não carregam
  const envios = useEnviosPedido(aberto, rota);
  useReiniciarAoTrocar(aberto, () => {
    setDevolvendo(false);
    setEnviandoPedido(false);
    setRecebendo(false);
  });
  const itens = lista.data?.items ?? [];
  const soma = itens.reduce((s, c) => s + parseNum(c.total), 0);
  const algumOculto = itens.some((c) => c.valores_ocultos || !c.total); // YT-10 (conferência cega) e custo-58 (custo oculto) escondem o total

  const excluir = async (ids: string[]) => {
    if (!(await confirm(`Excluir ${ids.length === 1 ? "a compra" : `${ids.length} compras`}?`, "O estoque que elas lançaram é estornado. Não dá para desfazer.", "Excluir", true))) return;
    try {
      const r = await api.call(api.client.POST(`/${rota}/excluir` as "/compras-produtos/excluir", { body: { ids } }));
      toast(`${contagem(r.afetados, "excluída", "excluídas")} · estoque estornado`);
      setSel([]);
      setAberto(null);
      qc.invalidateQueries({ queryKey: [rota] });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    }
  };
  const trocarSituacao = async (id: string, situacao_id: string, versao: string) => {
    try {
      const c = await comGerenteSituacao((codigo_gerente) => api.call(api.client.PUT(`/${rota}/{id}/situacao` as "/compras-produtos/{id}/situacao", { params: { path: { id } }, body: { situacao_id, versao, codigo_gerente } })));
      if (!c) return;
      toast(`Situação: ${c.situacao.nome}${c.estoque_lancado ? " · estoque lançado" : ""}`);
      qc.invalidateQueries({ queryKey: [rota] });
      qc.setQueryData(["compra", id], c);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível trocar a situação."), "erro", acaoDoConflito(e));
    }
  };
  const lerXML = async (file: File) => {
    try {
      const r = await api.upload<Schemas["CompraXML"]>("/compras/xml", file);
      if (!guardarPreviaCompraXML(r, file)) return toast(MSG_SEM_PREVIA, "erro");
      nav({ to: "/estoque/compras-produtos/nova" });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível ler o arquivo."), "erro");
    }
  };

  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Estoque</div>
          <h1>{cfg.titulo}</h1>
        </div>
        <div className="actions">
          <Popover
            align="right"
            trigger={gatilhoMais({ rotulo: "Mais" })}
          >
            {(close) => (
              <>
                {can("fiscal.compras.ver") && (
                  <Link to="/fiscal/notas-compras" className="it" onClick={close}>
                    <FileCode className="ic" />
                    Notas de compras
                  </Link>
                )}
                {can("estoque.compras.exportar") && <ItensExportar close={close} exportar={exportar} baixando={exportacao.baixando} />}
                {sel.length > 0 && can("estoque.compras.excluir") && (
                  <>
                    <div className="sep" />
                    <button className="it" style={{ color: "var(--danger)" }} onClick={() => (close(), excluir(sel))}>
                      <Trash className="ic" />
                      Excluir {contagem(sel.length, "selecionada", "selecionadas")}
                    </button>
                  </>
                )}
              </>
            )}
          </Popover>
          {cfg.tipo === "produto" && (
            <button className="btn sempre" onClick={() => setSugerindo(true)} data-testid="sugestao-de-compra">
              <ShoppingCart className="ic" />
              Sugestão de compra
            </button>
          )}
          {cfg.tipo === "produto" && can("estoque.compras.importar") && (
            <>
              <button className="btn" onClick={() => xml.current?.click()}>
                <FileCode className="ic" />
                Importar XML
              </button>
              <input ref={xml} type="file" accept=".xml,text/xml" hidden onChange={(e) => e.target.files?.[0] && lerXML(e.target.files[0])} data-testid="arquivo-xml" />
            </>
          )}
          <PeriodoPicker valor={periodo} onChange={setPeriodo} proximo />
          {can("estoque.compras.criar") && (
            <Link to={`/estoque/${rota}/nova`} className="btn primary" data-testid="nova-compra">
              <Plus className="ic" />
              Nova compra <span className="kbd">N</span>
            </Link>
          )}
        </div>
      </div>
      <EstoqueTabs />
      <ErroApoio consultas={[[situacoes, OQUE.situacoes], [centros, OQUE.centros], [lojas, OQUE.lojas]]} />
      <div className="quick reveal" role="group" aria-label="Situação">
        <button className={`q ${sit === "" ? "on" : ""}`} onClick={() => setSit("")}>
          Todas
        </button>
        {(situacoes.data ?? []).map((s) => (
          <button key={s.id} className={`q ${sit === s.id ? "on" : ""}`} onClick={() => setSit(s.id)}>
            <i className={`dot sit-${s.cor}`} style={{ background: "currentColor" }} />
            {s.nome}
          </button>
        ))}
        {cfg.tipo === "produto" && ((nAtrasadas.data?.total ?? 0) > 0 || soAtrasadas || nAtrasadas.isError) && (
          <button
            className={`q ${soAtrasadas ? "on" : ""}`}
            aria-pressed={soAtrasadas}
            onClick={() => setSoAtrasadas(!soAtrasadas)}
            data-testid="filtro-compras-atrasadas"
            title={nAtrasadas.isError && nAtrasadas.data === undefined ? "Não foi possível contar as compras atrasadas; o filtro funciona." : undefined}
          >
            Atrasadas <b className="num">{nAtrasadas.isError && nAtrasadas.data === undefined ? "—" : (nAtrasadas.data?.total ?? 0)}</b>
          </button>
        )}
      </div>
      <div className="toolbar reveal">
        <label className="filter-input">
          <MagnifyingGlass className="ic" />
          <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Fornecedor, número ou nº da NF-e" aria-label="Buscar compra" />
        </label>
        <ItemFiltro rotulo={cfg.tipo === "produto" ? "Produto" : "Serviço"} tipo={cfg.tipo} valor={produto?.id} nome={produto?.nome} aoEscolher={(i) => (setProduto(i), setSel([]))} aoLimpar={() => setProduto(null)} />
        {(lojas.data ?? []).length > 1 && <ChipFiltro rotulo="Loja" valor={loja} opcoes={(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))} aoEscolher={(v) => (setLoja(v), setSel([]))} alturaMax={320} comTitulo ausente="…" />}
        {(centros.data ?? []).length > 0 && <ChipFiltro rotulo="Centro de custo" valor={cc} opcoes={(centros.data ?? []).map((c) => ({ value: c.id, label: c.nome }))} aoEscolher={setCc} />}
      </div>
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="as compras"
        vazio={itens.length === 0 ? (
          <VazioPeriodo
            periodo={periodo}
            ultimoEm={lista.data?.ultimo_em}
            oque={cfg.tipo === "produto" ? "compra" : "compra de serviço"}
            artigo="a"
            onVer={setPeriodo}
            icon={cfg.tipo === "produto" ? <ShoppingCart className="ic" /> : <Wrench className="ic" />}
            acao={
              can("estoque.compras.criar") && (
                <Link to={`/estoque/${rota}/nova`} className="btn primary">
                  <Plus className="ic" />
                  Nova {cfg.tipo === "produto" ? "compra" : "compra de serviço"}
                </Link>
              )
            }
          />
        ) : null}
      >
        <>
          <TabelaResponsiva rotulo={cfg.titulo} className="table-wrap reveal" colunas={COLUNAS_COMPRAS} reiniciar={JSON.stringify([periodo, itens.map(i => i.id)])} lote={{ quantidade: sel.length, limpar: () => setSel([]), acoes: can("estoque.compras.excluir") ? <button className="btn" onClick={() => excluir(sel)}>Excluir selecionadas</button> : null }}><table>
              <thead>
                <tr>
                  <th style={{ width: 36 }}>
                    <input type="checkbox" aria-label="Selecionar todas" checked={sel.length === itens.length} onChange={(e) => setSel(e.target.checked ? itens.map((c) => c.id) : [])} />
                  </th>
                  <th>Nº</th>
                  <th>Fornecedor</th>
                  <th>Data</th>
                  <th>Situação</th>
                  <th className="r">Valor</th>
                  <th>NF-e</th>
                  <ThAcoes />
                </tr>
              </thead>
              <tbody>
                {itens.map((c, k) => (
                  <tr key={c.id} style={{ ["--i" as string]: k }} className={sel.includes(c.id) ? "sel" : ""} {...linhaClicavel(() => setAberto(c.id))} data-testid="linha-compra">
                    <td>
                      <input type="checkbox" aria-label={`Selecionar compra ${c.numero}`} checked={sel.includes(c.id)} onChange={(e) => setSel(e.target.checked ? [...sel, c.id] : sel.filter((x) => x !== c.id))} />
                    </td>
                    <td className="mono"><CelulaAbrir aoAbrir={() => setAberto(c.id)}>{c.numero}</CelulaAbrir></td>
                    <td>
                      <div className="cell-name">
                        <b>{c.fornecedor_nome}</b>
                        {c.fornecedor_fantasia !== c.fornecedor_nome && <small>{c.fornecedor_fantasia}</small>}
                      </div>
                    </td>
                    <td>
                      {dataBRd(c.data_emissao)}
                      {c.prevista_em && (
                        <small className="muted" style={{ display: "block" }}>
                          entrega {dataBRd(c.prevista_em)}
                          {c.confirmado_em && " · confirmada"}
                        </small>
                      )}
                      {c.atrasada && (
                        <small style={{ display: "block", color: "var(--danger)" }} data-testid="compra-atrasada">
                          atrasada {c.dias_atraso} {c.dias_atraso === 1 ? "dia" : "dias"}
                        </small>
                      )}
                    </td>
                    <td>
                      <SituacaoSelo s={c.situacao} />
                    </td>
                    <td className="r num">{c.valores_ocultos ? "—" : brl(c.total)}</td>
                    <td className="mono">{c.nfe_numero || <span className="muted">—</span>}</td>
                    <td>
                      <div className="row-act">
                        {c.situacao.permite_edicao && can("estoque.compras.editar") && (
                          <Link to={`/estoque/${rota}/$id/editar`} params={{ id: c.id }} className="icon-btn" aria-label={`Editar compra ${c.numero}`}>
                            <PencilSimple className="ic" />
                          </Link>
                        )}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table></TabelaResponsiva>
          <RodapePaginacao total={itens.length} nome="compras" extra={!algumOculto && <b className="num">{brl(soma)}</b>} botoes={false} />
        </>
      </CorpoDaLista>

      <Drawer open={!!aberto} onClose={() => setAberto(null)} label="Compra">
        {erroDoDetalhe(det) && <ErroCarregar q={det} oque="a compra" />}
        {compraAberta && (
          <>
            <div className="drawer-head">
              <div className="row1">
                <h2>Compra nº {compraAberta.numero}</h2>
                <SituacaoSelo s={compraAberta.situacao} />
                <div className="tools">
                  {podeImp && (
                    <button className="icon-btn" onClick={() => imprimirDocumento()} aria-label="Imprimir">
                      <Printer className="ic" />
                    </button>
                  )}
                  <button className="icon-btn" onClick={() => setAberto(null)} aria-label="Fechar">
                    <X className="ic" />
                  </button>
                </div>
              </div>
              <SeloAssinaturaXML verificacao={compraAberta.verificacao_xml} motivo />
              {compraAberta.conferencia && <ConferenciaNotaFaixa c={compraAberta.conferencia} />}
              <p>
                {compraAberta.fornecedor_nome} · emissão {dataBRd(compraAberta.data_emissao)}
                {compraAberta.nfe_numero && ` · NF-e ${compraAberta.nfe_numero}`}
              </p>
            </div>
            <div className="drawer-body">
              <AprovacaoCaixa tipo="compra" alvoId={compraAberta.id} />
              {/* tetos-57: o pagamento no ato desta compra, quando passa do teto do dia */}
              <AprovacaoCaixa tipo="pagamento" alvoId={compraAberta.id} soTeto />
              <div className="sec">
                <h3>Situação</h3>
                <Select
                  value={compraAberta.situacao.id}
                  onChange={(e) => trocarSituacao(compraAberta.id, e.target.value, compraAberta.atualizado_em)}
                  options={(situacoes.data ?? []).map((s) => ({ value: s.id, label: s.nome }))}
                  aria-label="Trocar situação"
                  disabled={!can("estoque.compras.editar")}
                />
                <small className="lanca" style={{ display: "block", marginTop: 6 }}>
                  {compraAberta.estoque_lancado ? <b>Estoque lançado na {compraAberta.loja_nome}</b> : "Esta situação não lança estoque"}
                </small>
              </div>
              <div className="sec">
                <TabelaResponsiva rotulo={`Compra nº ${compraAberta.numero}`} semEnvoltorioDesktop><table className="items">
                  <tbody>
                    {compraAberta.itens.map((it, i) => (
                      <tr key={i}>
                        <td>
                          {it.nome}
                          {it.detalhes && <small className="muted"> · {it.detalhes}</small>}
                          <br />
                          <small className="muted">
                            {compraAberta.quantidades_ocultas && it.tipo === "produto" ? `${it.unidade} · quantidade oculta (conferência cega)` : `${qtd(it.quantidade)} ${it.unidade} × ${brl(it.custo_unit)}`}
                            {parseNum(it.desconto) > 0 && ` − ${brl(it.desconto)}`}
                            {parseNum(it.fator) > 1 && ` · embalagem ×${qtd(it.fator)}`}
                            {parseNum(it.rateio) > 0 && ` · + ${brl(it.rateio)} de frete e impostos no custo`}
                          </small>
                        </td>
                        <td className="r num">{compraAberta.quantidades_ocultas && it.tipo === "produto" ? "—" : brl(it.subtotal)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table></TabelaResponsiva>
              </div>
              {!compraAberta.quantidades_ocultas && (
              <div className="sec">
                <div className="totals">
                  <span>Itens</span>
                  <span className="num">{brl(compraAberta.total_itens)}</span>
                  {parseNum(compraAberta.frete) > 0 && (
                    <>
                      <span>Frete{!compraAberta.frete_soma && " (fora do total)"}</span>
                      <span className="num">{brl(compraAberta.frete)}</span>
                    </>
                  )}
                  {parseNum(compraAberta.impostos) > 0 && (
                    <>
                      <span>Impostos{!compraAberta.impostos_soma && " (fora do total)"}</span>
                      <span className="num">{brl(compraAberta.impostos)}</span>
                    </>
                  )}
                  {parseNum(compraAberta.desconto) > 0 && (
                    <>
                      <span>Desconto</span>
                      <span className="num">{compraAberta.desconto_tipo === "percentual" ? `${n2(compraAberta.desconto)}%` : brl(compraAberta.desconto)}</span>
                    </>
                  )}
                  <span className="t">Total</span>
                  <span className="t num">{brl(compraAberta.total)}</span>
                </div>
              </div>
              )}
              {!compraAberta.quantidades_ocultas && (
              <div className="sec">
                <h3>Pagamento · {compraAberta.forma_pagamento === "parcelado" ? "parcelado" : "à vista"}</h3>
                <ul className="mini-list">
                  {compraAberta.parcelas.map((p) => (
                    <li key={p.numero}>
                      <span>
                        {p.numero}/{compraAberta.parcelas.length}
                      </span>
                      <span>{dataBRd(p.vencimento)}</span>
                      <b className="num">{brl(p.valor)}</b>
                    </li>
                  ))}
                </ul>
              </div>
              )}
              {compraAberta.antecipacao_parcial && (
                <div className="sec" data-testid="antecipacao-parcial">
                  <h3>ICMS antecipação parcial</h3>
                  <p className="muted" style={{ margin: "0 0 6px" }}>
                    Compra de {compraAberta.antecipacao_parcial.uf_origem} para revenda ({compraAberta.antecipacao_parcial.base_legal.split(";")[0]}).
                  </p>
                  <ul className="mini-list">
                    <li><span>Base (mercadorias sujeitas)</span><b className="num">{brl(compraAberta.antecipacao_parcial.base)}</b></li>
                    <li><span>Alíquota interna</span><b className="num">{n2(compraAberta.antecipacao_parcial.aliquota_interna)}%</b></li>
                    <li><span>{compraAberta.antecipacao_parcial.estimado ? "ICMS destacado estimado (sem XML da compra; deduzido)" : "ICMS destacado na nota (deduzido)"}</span><b className="num">{brl(compraAberta.antecipacao_parcial.icms_destacado)}</b></li>
                    {parseNum(compraAberta.antecipacao_parcial.reducao_pct) > 0 && (
                      <li><span>Redução ME/EPP, só se pago até o vencimento</span><b className="num">{n2(compraAberta.antecipacao_parcial.reducao_pct)}%</b></li>
                    )}
                    <li><span>Devido nesta compra</span><b className="num" data-testid="antecipacao-devido">{brl(compraAberta.antecipacao_parcial.devido)}</b></li>
                  </ul>
                  <p style={{ margin: "6px 0 0" }}>
                    Conta a pagar do mês {compraAberta.antecipacao_parcial.competencia.slice(5)}/{compraAberta.antecipacao_parcial.competencia.slice(0, 4)}: <b className="num">{brl(compraAberta.antecipacao_parcial.total_do_mes)}</b>, vence em {dataBRd(compraAberta.antecipacao_parcial.vencimento)} (DAE {compraAberta.antecipacao_parcial.codigo_receita}).
                  </p>
                </div>
              )}
              {(compraAberta.observacoes || compraAberta.observacoes_internas) && (
                <div className="sec">
                  <h3>Observações</h3>
                  {compraAberta.observacoes && <p style={{ margin: "0 0 6px", whiteSpace: "pre-wrap" }}>{compraAberta.observacoes}</p>}
                  {compraAberta.observacoes_internas && <p className="muted" style={{ margin: 0, whiteSpace: "pre-wrap" }}>{compraAberta.observacoes_internas}</p>}
                </div>
              )}
              <EnviosDoPedido compraId={compraAberta.id} rota={rota} />
              {rota === "compras-produtos" && <PrevisaoDaCompra compraId={compraAberta.id} />}
              {rota === "compras-produtos" && <RecebimentosDaCompra compraId={compraAberta.id} recebimento={compraAberta.recebimento} />}
              {rota === "compras-produtos" && <DevolucoesDaCompra compraId={compraAberta.id} temNotaOrigem={Boolean(compraAberta.nfe_chave)} />}
              <div className="sec" data-testid="compra-anexos">
                <h3>Anexos</h3>
                <Anexos entidade="compra" id={compraAberta.id} podeEditar={can("estoque.compras.editar")} vazio="Nenhum anexo. Guarde aqui a nota do fornecedor, o boleto e o comprovante." />
              </div>
              <TarefasDaConta origemTipo="compra" origemId={compraAberta.id} />
              <div className="sec muted" style={{ fontSize: 12 }}>
                Cadastrada em {dataHoraBR(compraAberta.criado_em)}
              </div>
            </div>
            <div className="drawer-foot">
              <AgendarRetorno tipo="tarefa" origemTipo="compra" origemId={compraAberta.id} titulo={`Tarefa sobre a compra nº ${compraAberta.numero}`} />
              {can("financeiro.pagar.ver") && (compraAberta.situacao.lancamento === "financeiro" || compraAberta.situacao.lancamento === "estoque_financeiro") && (
                <Link to="/financeiro/contas-a-pagar" search={{ origem: "compra", origem_id: compraAberta.id } as never} className="btn" data-testid="ver-no-financeiro">
                  <CreditCard className="ic" />
                  Ver no financeiro
                </Link>
              )}
              {can("estoque.compras.editar") && !compraAberta.quantidades_ocultas && !oculto(compraAberta, "custo") && (
                <button className="btn" onClick={() => setEnviandoPedido(true)} data-testid="enviar-ao-fornecedor">
                  <PaperPlaneTilt className="ic" />
                  Enviar ao fornecedor
                </button>
              )}
              {rota === "compras-produtos" && !compraAberta.estoque_lancado && compraAberta.recebimento !== "recebida" && compraAberta.situacao.lancamento !== "estoque" && compraAberta.situacao.lancamento !== "estoque_financeiro" && can("estoque.compras.editar") && (
                <button className="btn" onClick={() => setRecebendo(true)} data-testid="receber-compra">
                  <Package className="ic" />
                  Receber mercadoria
                </button>
              )}
              {rota === "compras-produtos" && (compraAberta.estoque_lancado || compraAberta.tem_recebimento) && can("estoque.compras.devolver") && (
                <button className="btn" onClick={() => setDevolvendo(true)} data-testid="devolver-ao-fornecedor">
                  <ArrowUUpLeft className="ic" />
                  Devolver ao fornecedor
                </button>
              )}
              {can("estoque.compras.excluir") && compraAberta.situacao.permite_edicao && !compraAberta.tem_devolucao && !compraAberta.tem_recebimento && (
                <button className="btn" onClick={() => excluir([compraAberta.id])}>
                  <Trash className="ic" />
                  Excluir
                </button>
              )}
              {can("estoque.compras.editar") && compraAberta.situacao.permite_edicao && !compraAberta.quantidades_ocultas && !compraAberta.tem_devolucao && !compraAberta.tem_recebimento && (
                <Link to={`/estoque/${rota}/$id/editar`} params={{ id: compraAberta.id }} className="btn primary">
                  <PencilSimple className="ic" />
                  Editar
                </Link>
              )}
            </div>
          </>
        )}
      </Drawer>
      {aberto && det.data && <EnviarPedidoModal compraId={aberto} rota={rota} numero={det.data.numero} jaEnviado={(envios.data?.length ?? 0) > 0} open={enviandoPedido} onClose={() => setEnviandoPedido(false)} />}
      {aberto && <ReceberCompraModal compraId={aberto} open={recebendo} onClose={() => setRecebendo(false)} />}
      <SugestaoCompraModal open={sugerindo} onClose={() => setSugerindo(false)} />
      {aberto && <DevolucaoCompraModal temNotaOrigem={Boolean(det.data?.nfe_chave)} compraId={aberto} open={devolvendo} onClose={() => setDevolvendo(false)} />}
      {node}
      {gerenteSituacao}
      {exportacao.node}
    </>
  );
}

// ---------------- Formulário ----------------

const ROTULO_DIV: Record<string, string> = { quantidade: "quantidade", preco: "preço", item_faltando: "falta na nota", item_a_mais: "a mais na nota", recebido: "difere do recebido" };

// COM-03: faixa de divergências entre a nota importada e o pedido de compra (pedido × nota × recebido). Só informa; não trava nada.
function ConferenciaNotaFaixa({ c, onTrocar }: { c: Schemas["ConferenciaNota"]; onTrocar?: (pedidoId: string) => void }) {
  const tom = !c.pedido_id ? "" : c.divergencias ? "warn" : "ok";
  return (
    <div className={`note ${tom}`} data-testid="conferencia-nota">
      <div style={{ flex: 1, minWidth: 0 }}>
        <b>{c.pedido_numero ? `Conferência com o pedido nº ${c.pedido_numero}` : "Conferência com o pedido de compra"}:</b> {c.mensagem}
        {onTrocar && (c.candidatos.length > 1 || (c.candidatos.length === 1 && c.candidatos[0].id !== c.pedido_id)) && (
          <label style={{ display: "flex", flexWrap: "wrap", alignItems: "center", gap: 8, marginTop: 8, minHeight: 44 }}>
            Vincular a outro pedido
            <select value={c.pedido_id ?? ""} onChange={(e) => e.target.value && onTrocar(e.target.value)} data-testid="conferencia-trocar-pedido" style={{ minHeight: 44, fontSize: 16, maxWidth: "100%" }}>
              {!c.pedido_id && <option value="">Escolha um pedido</option>}
              {c.candidatos.map((p) => (
                <option key={p.id} value={p.id}>
                  Pedido nº {p.numero} · {dataBRd(p.data)} · {brl(p.total)} · {p.em_comum} {p.em_comum === 1 ? "item" : "itens"} em comum
                </option>
              ))}
            </select>
          </label>
        )}
        {c.linhas.length > 0 && (
          <ul style={{ listStyle: "none", margin: "8px 0 0", padding: 0, display: "grid", gap: 6 }}>
            {c.linhas.map((l, i) => (
              <li key={i} data-testid="conferencia-linha" style={{ display: "flex", flexWrap: "wrap", gap: "2px 12px", minHeight: 44, alignItems: "center" }}>
                <b style={{ flex: "1 1 160px", minWidth: 0, overflowWrap: "anywhere" }}>{l.nome}</b>
                <span className="num">pedido {l.pedido || "—"} · nota {l.nota || "—"}{parseNum(l.recebido) ? ` · recebido ${l.recebido}` : ""}</span>
                <span className="num">{l.preco_pedido ? `R$ ${n2(l.preco_pedido)}` : "—"} → {l.preco_nota ? `R$ ${n2(l.preco_nota)}` : "—"}</span>
                <span>{l.divergencias.length ? l.divergencias.map((d) => (d === "item_a_mais" && !l.item_id ? "a mais na nota (produto sem cadastro: veja abaixo)" : (ROTULO_DIV[d] ?? d))).join(", ") : l.dentro_tolerancia ? "dentro da tolerância" : "confere"}</span>
              </li>
            ))}
          </ul>
        )}
        {c.total_divergente && (
          <div className="num" style={{ marginTop: 6 }}>
            Total dos itens: pedido {brl(c.pedido_total_itens)} · nota {brl(c.nota_total_itens)}
          </div>
        )}
      </div>
    </div>
  );
}

type Linha = { n_item_xml?: number; item_id: string; tipo: "produto" | "servico"; nome: string; codigo: string; unidade: string; detalhes: string; quantidade: string; custo_unit: string; desconto: string; embalagem?: boolean; emb?: { id: string; sigla: string; fator: number }; fatorCad?: number; controla_lote?: boolean; validade_obrigatoria?: boolean; lote?: LoteCampos; uso_consumo?: boolean; ativo_imobilizado?: boolean };
type ParcelaF = { vencimento: string; valor: string; forma: string; desconto_pct?: string; desconto_ate?: string };
type Pessoa = { id: string; nome: string };

/** OE-10: troca a unidade da linha (a base ou uma embalagem); o custo acompanha: custo por caixa = custo por unidade × fator. */
const trocarUnidade = (l: Linha, e: Embalagem | undefined): Linha => {
  const antes = l.emb?.fator ?? 1;
  const depois = e ? parseNum(e.fator) : 1;
  const custo = parseNum(l.custo_unit);
  return { ...l, embalagem: false, emb: e ? { id: e.id, sigla: e.sigla, fator: depois } : undefined, custo_unit: custo ? n2(arred((custo / antes) * depois, 4)) : l.custo_unit };
};

/** Linha digitada em embalagem que já não existe: passa para a unidade base (quantidade × fator, custo ÷ fator). */
const linhaNaBase = (l: Linha, base: string): Linha => {
  const fator = l.fatorCad && l.fatorCad > 1 ? l.fatorCad : 1;
  const custo = parseNum(l.custo_unit);
  return { ...l, embalagem: false, fatorCad: undefined, unidade: base, quantidade: quantidadeEditavel(arred((parseNum(l.quantidade) || 0) * fator, 3)), custo_unit: custo ? numeroEntre(arred(custo / fator, 4), 2, 4) : l.custo_unit };
};

/**
 * Unidade da linha de compra. Produto com uma só embalagem de compra (a «unidade de compra» do cadastro) segue com a caixinha
 * «Por embalagem»; com mais de uma, ou com embalagem escolhida, vira a escolha da unidade.
 */
function UnidadeDaCompra({ l, aoEscolher, aoMarcar, aoVoltarParaBase, erro }: { l: Linha; aoEscolher: (e: Embalagem | undefined) => void; aoMarcar: (v: boolean) => void; aoVoltarParaBase: (base: string) => void; erro?: string }) {
  const q = useEmbalagens(l.item_id);
  // Compra salva numa embalagem que depois foi excluída (embalagem_id nulo, fator > 1) e o cadastro já não tem fator de compra: a
  // linha abre na unidade base, com a quantidade convertida, em vez de falhar ao salvar («em_embalagem» sem fator no cadastro).
  const semFatorNoCadastro = !!q.data && !(parseNum(q.data.fator_compra) > 1);
  const orfa = !l.emb && !!l.embalagem && semFatorNoCadastro;
  const baseSigla = q.data?.unidade_sigla;
  useEffect(() => {
    if (orfa && baseSigla) aoVoltarParaBase(baseSigla);
  });
  const lista = embalagensDe(q.data, "compra");
  const base = q.data?.unidade_sigla || l.unidade; // a linha salva guarda a sigla da embalagem; o estoque conta na unidade base
  const simples = !l.emb && lista.length <= 1 && (lista.length === 0 || lista[0].padrao_compra);
  if (simples)
    return (
      <>
        {l.fatorCad && (
          <label className="ck">
            <input type="checkbox" checked={!!l.embalagem} onChange={(e) => aoMarcar(e.target.checked)} /> Por embalagem (×{qtd(l.fatorCad)})
          </label>
        )}
        {/* sem isto a falha escondia a escolha da embalagem, como se o produto não tivesse nenhuma; compacto: a célula da linha é estreita */}
        <ErroOpcoes q={q} oque={OQUE.embalagens} compacto />
      </>
    );
  return (
    <>
      <SeletorEmbalagem itemId={l.item_id} uso="compra" valor={l.emb?.id ?? ""} base={base} rotulo={l.nome} aoMudar={aoEscolher} invalido={!!erro} />
      {l.emb && (
        <span className="emb-conta" data-testid="conta-embalagem">
          {contaEmbalagem(l.emb, l.quantidade, base)} entram no estoque{parseNum(l.custo_unit) ? ` · custo unitário R$ ${numeroEntre(parseNum(l.custo_unit) / l.emb.fator, 2, 4)}` : ""}
        </span>
      )}
      {erro && <span className="emb-conta neg">{erro}</span>}
    </>
  );
}

// o serviço genérico escolhido na busca já é a marca da linha (a API decide do mesmo jeito)
const marcaDoCodigo = (codigo: string): Pick<Linha, "uso_consumo" | "ativo_imobilizado"> => (codigo === "USO-CONSUMO" ? { uso_consumo: true } : codigo === "ATIVO-IMOBILIZADO" ? { ativo_imobilizado: true } : {});

// O total do item arredonda em centavos, como a API, para a soma da tela fechar com a compra.
const sub = (l: Linha) => Math.max(0, arred((parseNum(l.quantidade) || 0) * (parseNum(l.custo_unit) || 0) - (parseNum(l.desconto) || 0)));

export function CompraForm({ rota, id }: { rota: RotaCompra; id?: string }) {
  const configGerais = useConfigGerais();
  const gerais = configGerais.data;
  const casasValores = gerais?.casas_valores ?? 2;
  const cfg = TIPOC[rota];
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const { comGerente, node: gerenteNode } = useCodigoGerente();
  const intencao = useIntencao(); // a compra paga no ato não se repete se a resposta se perder
  const can = useCan();
  const me = useMe();
  const custoOculto = useCustoOculto(); // custo-58: os valores não vêm; a tela devolve em branco e a API mantém o gravado
  const situacoes = useSituacoes();
  const centros = useCentros();
  const existente = useQuery({ queryKey: ["compra", id], enabled: !!id, queryFn: () => api.call(api.client.GET(`/${rota}/{id}` as "/compras-produtos/{id}", { params: { path: { id: id! } } })) });
  // erro-silencioso: só preenche o texto padrão das observações e a nota do custo; a API aplica a configuração na gravação
  const config = useQuery({ queryKey: ["estoque-config"], queryFn: () => api.call(api.client.GET("/estoque/configuracoes")), retry: false });
  // Prévia do próximo número; sem ela (falhou) o campo fica vazio e, sem editar, a API numera a compra na gravação (UX-24)
  const num = useQuery({ queryKey: ["numeracao"], queryFn: () => api.call(api.client.GET("/estoque/numeracao")), retry: false });
  const previaNum = num.isError && num.data === undefined ? "" : String((num.data?.compras ?? 0) + 1);

  const [recusa, setRecusa] = useState(""); // edicao-58: recusa de alteração em compra já lançada
  const [numero, setNumero] = useState("");
  const [editNum, setEditNum] = useState(false);
  const [forn, setForn] = useState<Pessoa | null>(null);
  const [cadastrandoForn, setCadastrandoForn] = useState(false); // compra de serviço: o fornecedor novo entra sem sair do formulário
  const [transp, setTransp] = useState<Pessoa | null>(null);
  const [emissao, setEmissao] = useState(hoje());
  const [situacao, setSituacao] = useState("");
  const [nfe, setNfe] = useState("");
  const [chave, setChave] = useState("");
  const [xmlImportado, setXMLImportado] = useState<Pick<Schemas["CompraXML"], "verificacao_xml" | "comprovante_xml" | "nfe_chave">>();
  const [cc, setCc] = useState("");
  const [linhas, setLinhas] = useState<Linha[]>([]);
  const idsLinhas = useLinhasComId();
  const [frete, setFrete] = useState("");
  const [freteSoma, setFreteSoma] = useState(true);
  const [impostos, setImpostos] = useState("");
  const [impSoma, setImpSoma] = useState(false);
  const [desc, setDesc] = useState("");
  const [descTipo, setDescTipo] = useState<"valor" | "percentual">("valor");
  const [pag, setPag] = useState<"avista" | "parcelado">("avista");
  const [venc, setVenc] = useState(hoje());
  const [forma, setForma] = useState("boleto");
  const [nParc, setNParc] = useState("3");
  const [intervalo, setIntervalo] = useState("30");
  const [parcelas, setParcelas] = useState<ParcelaF[] | null>(null); // null = geradas automaticamente
  // OE-11: condição de pagamento escolhida (gera as parcelas; o usuário ainda edita parcela a parcela)
  const condicoes = useCondicoes();
  const [condicaoId, setCondicaoId] = useState("");
  const [condOrigem, setCondOrigem] = useState("");
  const [condErro, setCondErro] = useState("");
  const [descAvista, setDescAvista] = useState<{ pct: string; ate: string } | null>(null);
  const editouParc = useRef(false);
  const condManual = useRef(false);
  const padraoFeito = useRef(false);
  const [obs, setObs] = useState("");
  const [obsInt, setObsInt] = useState("");
  const [extras, setExtras] = useState<Record<string, unknown>>({});
  const [cotacao, setCotacao] = useState<string | undefined>();
  const [semVinculo, setSemVinculo] = useState<Schemas["ItemXML"][]>([]);
  const [resolvendo, setResolvendo] = useState<number | null>(null);
  const [fornXML, setFornXML] = useState<Schemas["FornecedorXML"] | null>(null);
  // COM-03: conferência da nota com o pedido de compra (só informa)
  const [conferenciaBruta, setConferencia] = useState<Schemas["ConferenciaNota"] | null>(null);
  const [fornDaNota, setFornDaNota] = useState<string | null>(null);
  // a conferência e o vínculo valem só para o fornecedor da nota: trocar o fornecedor tira a faixa e o vínculo (a importação nunca trava por isso)
  const conferencia = conferenciaBruta && forn?.id === fornDaNota ? conferenciaBruta : null;
  const trocarPedidoConferencia = async (pedidoId: string) => {
    const arq = arquivoXMLLido();
    if (!arq) return;
    try {
      const r = await api.upload<Schemas["CompraXML"]>(`/compras/xml?pedido_id=${pedidoId}`, arq);
      setConferencia(r.conferencia ?? null);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível conferir com este pedido."), "erro");
    }
  };
  const [erros, setErros] = useState<Record<string, string>>({});
  // UX-22b: as células da grade de itens marcam o erro com `input.invalid`, não com o `Field`; a embalagem, com `select.invalid` (UX-22c)
  const irParaErro = useIrParaErro(".has-error, input.invalid, select.invalid");
  // COM-02: fornecedor em espera avisa (grava depois de confirmar); bloqueado recusa
  const [confirmaEspera, setConfirmaEspera] = useState(false);
  const fornCompra = useQuery({ queryKey: ["fornecedor", forn?.id], enabled: !!forn, queryFn: () => api.call(api.client.GET("/fornecedores/{id}", { params: { path: { id: forn!.id } } })) });
  const compraSit = fornCompra.data?.compra_situacao ?? "liberado";
  useReiniciarAoTrocar(forn?.id, () => { setConfirmaEspera(false); });
  const [salvando, setSalvando] = useState(false);
  const [versao, setVersao] = useState<string>();
  const alterado = useRef(false);
  const [tocou, setTocou] = useState(false); // ROB-21: o `alterado` não re-renderiza; este alimenta o aviso de saída
  const saida = useSaidaSegura(tocou);
  const alterar = <T,>(setter: (valor: T) => void) => (valor: T) => {
    alterado.current = true;
    setTocou(true);
    setter(valor);
  };

  // texto padrão das compras novas
  useEffect(() => {
    if (!id && config.data?.texto_compras && !obs) setObs(config.data.texto_compras);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- texto padrão só quando a configuração chega; não sobrescreve o que a pessoa digitou
  }, [config.data]);
  useEffect(() => {
    if (!situacao && situacoes.data && !id) setSituacao(situacoes.data.find((s) => s.padrao)?.id ?? situacoes.data[0]?.id ?? "");
  }, [situacoes.data, situacao, id]);
  // edição
  useEffect(() => {
    const d = existente.data;
    if (!d || alterado.current) return;
    if (d.quantidades_ocultas) { // YT-10: conferência cega; sem ver as quantidades não dá para editar a compra
      toast("Esta compra está em conferência cega: as quantidades ficam ocultas até a gerência liberar.", "erro");
      nav({ to: `/estoque/${rota}` });
      return;
    }
    setNumero(String(d.numero));
    setForn({ id: d.fornecedor_id, nome: d.fornecedor_nome });
    setTransp(d.transportadora_id ? { id: d.transportadora_id, nome: d.transportadora_nome } : null);
    setEmissao(d.data_emissao);
    setSituacao(d.situacao.id);
    setNfe(d.nfe_numero);
    setChave(d.nfe_chave);
    setCc(d.centro_custo_id ?? "");
    setLinhas(d.itens.map((it) => ({ n_item_xml: it.n_item_xml ?? undefined, item_id: it.item_id, tipo: it.tipo as "produto", nome: it.nome, codigo: it.codigo, unidade: it.unidade, detalhes: it.detalhes, quantidade: quantidadeEditavel(it.quantidade), custo_unit: unitario(it.custo_unit), desconto: parseNum(it.desconto) ? n2(it.desconto) : "", ...(it.embalagem_id ? { emb: { id: it.embalagem_id, sigla: it.embalagem_sigla, fator: parseNum(it.fator) } } : { embalagem: parseNum(it.fator) > 1, fatorCad: parseNum(it.fator) > 1 ? parseNum(it.fator) : undefined }), controla_lote: it.controla_lote, uso_consumo: it.uso_consumo || undefined, ativo_imobilizado: it.ativo_imobilizado || undefined, lote: { lote: it.lote, validade: it.lote_validade, fabricacao: it.lote_fabricacao } })));
    setFrete(parseNum(d.frete) ? n2(d.frete) : "");
    setFreteSoma(d.frete_soma);
    setImpostos(parseNum(d.impostos) ? n2(d.impostos) : "");
    setImpSoma(d.impostos_soma);
    setDesc(parseNum(d.desconto) ? n2(d.desconto) : "");
    setDescTipo(d.desconto_tipo as "valor");
    setPag(d.forma_pagamento as "avista");
    if (d.parcelas[0]) {
      setVenc(d.parcelas[0].vencimento);
      setForma(d.parcelas[0].forma);
    }
    editouParc.current = condManual.current = true; // a compra já tem as parcelas: só uma nova escolha da condição as refaz
    setCondicaoId(d.condicao_pagamento_id ?? "");
    setDescAvista(d.forma_pagamento !== "parcelado" && d.parcelas[0]?.desconto_pct && d.parcelas[0].desconto_ate ? { pct: d.parcelas[0].desconto_pct, ate: d.parcelas[0].desconto_ate } : null);
    setParcelas(d.forma_pagamento === "parcelado" ? d.parcelas.map((p) => ({ vencimento: p.vencimento, valor: n2(p.valor), forma: p.forma, desconto_pct: p.desconto_pct ?? undefined, desconto_ate: p.desconto_ate ?? undefined })) : null);
    setObs(d.observacoes);
    setObsInt(d.observacoes_internas);
    setExtras(d.campos_extras);
    setCotacao(d.cotacao_id ?? undefined);
    setVersao(d.atualizado_em);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- carrega a compra só quando os dados chegam; `nav`, `rota` e `toast` não podem recarregar o formulário em edição
  }, [existente.data]);
  // veio do "Importar XML"
  useEffect(() => {
    if (id) return;
    const x = consumirPreviaCompraXML();
    if (!x) return;
    setTocou(true);
    setXMLImportado({ verificacao_xml: x.verificacao_xml, comprovante_xml: x.comprovante_xml, nfe_chave: x.nfe_chave });
    setNfe(x.nfe_numero);
    setChave(x.nfe_chave);
    setEmissao(x.data_emissao);
    setConferencia(x.conferencia ?? null);
    setFornDaNota(x.fornecedor.id ?? null);
    if (x.fornecedor.id) setForn({ id: x.fornecedor.id, nome: x.fornecedor.fantasia || x.fornecedor.nome });
    else setFornXML(x.fornecedor);
    if (x.transportadora_id) setTransp({ id: x.transportadora_id, nome: "Transportadora da nota" });
    setFrete(parseNum(x.frete) ? n2(x.frete) : "");
    setLinhas(x.itens.filter((i) => i.item_id).map((i) => ({ n_item_xml: i.n_item_xml || undefined, item_id: i.item_id!, tipo: "produto", nome: i.item_nome, codigo: i.codigo, unidade: i.embalagem_id ? i.unidade : i.unidade, ...(i.embalagem_id ? { emb: { id: i.embalagem_id, sigla: i.embalagem_sigla, fator: parseNum(i.embalagem_fator) } } : {}), detalhes: "", quantidade: quantidadeEditavel(i.quantidade), custo_unit: unitario(i.custo_unit), desconto: "", controla_lote: i.controla_lote, lote: { lote: i.lote, validade: i.validade, fabricacao: i.fabricacao } })));
    setSemVinculo(x.itens.filter((i) => !i.item_id));
    if (x.parcelas.length > 1) {
      setPag("parcelado");
      setParcelas(x.parcelas.map((p) => ({ vencimento: p.vencimento, valor: n2(p.valor), forma: "boleto" })));
    } else if (x.parcelas[0]) setVenc(x.parcelas[0].vencimento);
    if (x.ja_importada) toast(`Atenção: esta nota já está na compra nº ${x.ja_importada}.`, "erro");
    else toast("Nota lida. Confira os itens e salve.");
    // eslint-disable-next-line react-hooks/exhaustive-deps -- lê a nota importada uma vez, na montagem
  }, []);

  const prod = linhas.map((l, i) => ({ l, i })).filter((x) => x.l.tipo === "produto");
  const serv = linhas.map((l, i) => ({ l, i })).filter((x) => x.l.tipo === "servico");
  const totalItens = linhas.reduce((s, l) => s + sub(l), 0);
  const descValor = descTipo === "percentual" ? (totalItens * (parseNum(desc) || 0)) / 100 : parseNum(desc) || 0;
  const total = arred(totalItens - descValor + (freteSoma ? parseNum(frete) || 0 : 0) + (impSoma ? parseNum(impostos) || 0 : 0));
  const geradas: ParcelaF[] = (() => {
    const n = Math.max(1, Math.min(48, Math.floor(parseNum(nParc) || 1)));
    const base = Math.floor((total / n) * 100) / 100;
    const dias = Math.max(0, Math.floor(parseNum(intervalo) || 30));
    return Array.from({ length: n }, (_, k) => ({ vencimento: dias === 30 ? somaDias(venc, 0, k) : somaDias(venc, dias * k), valor: n2(k === n - 1 ? total - base * (n - 1) : base), forma }));
  })();
  const parcelasFinal: ParcelaF[] = pag === "parcelado" ? (parcelas ?? geradas) : [{ vencimento: venc, valor: n2(total), forma, desconto_pct: descAvista?.pct, desconto_ate: descAvista?.ate }];
  const temDesc = parcelasFinal.some((p) => p.desconto_pct && p.desconto_ate);
  const aplicarCondicao = async (cid: string, origem = "") => {
    setCondicaoId(cid);
    setCondOrigem(origem);
    setCondErro("");
    editouParc.current = false;
    if (!cid) return (setDescAvista(null), setParcelas(null));
    if (!(total > 0)) return;
    try {
      const r = await simularCondicao(cid, apiNum(n2(total)) ?? "", emissao);
      if (!r.valida) return setCondErro(r.mensagem ?? "A condição não fecha para este total.");
      const ps: ParcelaF[] = r.parcelas.map((p) => ({ vencimento: p.vencimento, valor: n2(p.valor), forma, desconto_pct: p.desconto_pct ?? undefined, desconto_ate: p.desconto_ate ?? undefined }));
      if (ps.length === 1) {
        setPag("avista");
        setVenc(ps[0].vencimento);
        setDescAvista(ps[0].desconto_pct && ps[0].desconto_ate ? { pct: ps[0].desconto_pct, ate: ps[0].desconto_ate } : null);
        setParcelas(null);
      } else {
        setPag("parcelado");
        setDescAvista(null);
        setParcelas(ps);
      }
    } catch (e) {
      setCondErro(msgErroLocal(e, "Não foi possível gerar as parcelas."));
    }
  };
  // total ou emissão mudaram: a condição escolhida (e ainda não editada à mão) refaz as parcelas
  useEffect(() => {
    if (!condicaoId || editouParc.current) return;
    const t = setTimeout(() => void aplicarCondicao(condicaoId, condOrigem), 300);
    return () => clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- reaplica a condição só quando muda o total ou a emissão; trocar a condição já aplica na hora
  }, [total, emissao]);
  // compra nova: a condição padrão da empresa vem escolhida (a do fornecedor passa na frente)
  useEffect(() => {
    if (id || padraoFeito.current || condManual.current || !condicoes.data) return;
    padraoFeito.current = true;
    const p = condicoes.data.find((c) => c.padrao && c.ativa);
    if (p && !condicaoId) void aplicarCondicao(p.id, "Padrão da empresa");
    // eslint-disable-next-line react-hooks/exhaustive-deps -- condição padrão uma vez, quando as condições chegam
  }, [condicoes.data]);
  const somaParc = parcelasFinal.reduce((s, p) => s + (parseNum(p.valor) || 0), 0);
  const sitAtual = situacoes.data?.find((s) => s.id === situacao);

  // YT-01: item da nota sem cadastro vira produto novo (dados do XML + código do fornecedor) ou é ignorado (uso e consumo: só o financeiro)
  const cadastrarDaNota = async (x: Schemas["ItemXML"], k: number) => {
    setResolvendo(k);
    try {
      const p = await api.call(api.client.POST("/produtos/da-nfe", { body: { nome: x.nome, ncm: x.ncm, cest: x.cest, unidade: x.unidade, ean: x.ean, custo: x.custo_unit, fornecedor_id: forn?.id, codigo_no_fornecedor: x.codigo } }));
      alterar(setLinhas)((ls) => [...ls, { n_item_xml: x.n_item_xml || undefined, item_id: p.id, tipo: "produto", nome: p.nome, codigo: p.codigo, unidade: p.unidade_sigla, detalhes: "", quantidade: quantidadeEditavel(x.quantidade), custo_unit: unitario(x.custo_unit), desconto: "" }]);
      setSemVinculo((l) => l.filter((_, j) => j !== k));
      qc.invalidateQueries({ queryKey: ["produtos"] }); // chave-dinamica: [rota, "lista", …] em itens/ItensLista.tsx (rota = produtos)
      toast(`Produto «${p.nome}» cadastrado e incluído na compra.`);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível cadastrar o produto agora."), "erro");
    } finally {
      setResolvendo(null);
    }
  };
  // o item que não é mercadoria vira o serviço genérico da marca: uso e consumo (YT-01) ou ativo imobilizado (CT-10)
  // acao-sem-aviso:ok quem chama (ignorarDaNota e marcarLinha) trata a recusa e avisa com toast
  const linhaDaMarca = async (ativo: boolean, resto: Pick<Linha, "n_item_xml" | "detalhes" | "quantidade" | "custo_unit" | "desconto">): Promise<Linha> => {
    const s = await api.call(ativo ? api.client.POST("/servicos/ativo-imobilizado") : api.client.POST("/servicos/uso-consumo"));
    return { ...resto, item_id: s.id, tipo: "servico", nome: s.nome, codigo: s.codigo, unidade: s.unidade_sigla, ...marcaDoCodigo(s.codigo) };
  };
  const avisoDaMarca = (ativo: boolean) => `Item ${ativo ? "do ativo imobilizado" : "de uso e consumo"}: entra só no financeiro, sem estoque.`;
  const ignorarDaNota = async (x: Schemas["ItemXML"], k: number, ativo = false) => {
    setResolvendo(k);
    try {
      const nova = await linhaDaMarca(ativo, { n_item_xml: x.n_item_xml || undefined, detalhes: x.nome.slice(0, 500), quantidade: quantidadeEditavel(x.quantidade), custo_unit: unitario(x.custo_unit), desconto: "" });
      alterar(setLinhas)((ls) => [...ls, nova]);
      setSemVinculo((l) => l.filter((_, j) => j !== k));
      toast(avisoDaMarca(ativo));
    } catch (e) {
      toast(msgErroSimples(e, ativo ? "Não foi possível marcar o item agora." : "Não foi possível ignorar o item agora."), "erro");
    } finally {
      setResolvendo(null);
    }
  };
  // a linha que já está na compra (digitada ou ligada a um produto) também se marca: mantém o item da NF-e, a quantidade e o valor
  const marcarLinha = async (i: number, ativo: boolean) => {
    const l = linhas[i];
    try {
      const nome = l.tipo === "produto" ? [l.nome, l.detalhes].filter(Boolean).join(" · ") : l.detalhes;
      const nova = await linhaDaMarca(ativo, { n_item_xml: l.n_item_xml, detalhes: nome.slice(0, 500), quantidade: l.quantidade, custo_unit: l.custo_unit, desconto: l.desconto });
      alterar(setLinhas)((ls) => ls.map((x, j) => (j === i && x.item_id === l.item_id ? nova : x)));
      toast(avisoDaMarca(ativo));
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível marcar o item agora."), "erro");
    }
  };
  const avisarFalha = useAvisarFalha(); // ROB-86: a API recusar o produto lido ou a carga do fornecedor avisa em vez de sumir
  const adicionar = avisarFalha(async (sug: { id: string; tipo: string; embalagem_id?: string | null }) => {
    const embId = sug.embalagem_id ?? undefined; // OE-10: o código lido era o de uma embalagem (a caixa)
    if (linhas.some((l) => l.item_id === sug.id && l.emb?.id === embId)) {
      alterar(setLinhas)((ls) => ls.map((l) => (l.item_id === sug.id && l.emb?.id === embId ? { ...l, quantidade: quantidadeEditavel((parseNum(l.quantidade) || 0) + 1) } : l)));
      return;
    }
    const p = await custoDoItem(sug.id, "compra", sug.tipo as "produto" | "servico");
    if (p.possui_variacoes) return toast("Escolha a variação do produto.", "erro");
    const custo = p.tipo === "produto" ? p.custo : p.custo_final;
    let emb: Linha["emb"];
    if (embId) {
      const e = (await api.call(api.client.GET("/produtos/{id}/embalagens", { params: { path: { id: sug.id } } }))).embalagens.find((x) => x.id === embId);
      if (e && (e.uso === "compra" || e.uso === "ambos")) emb = { id: e.id, sigla: e.sigla, fator: parseNum(e.fator) };
    }
    alterar(setLinhas)((ls) => [...ls, { item_id: p.id, tipo: p.tipo as Linha["tipo"], nome: p.nome, codigo: p.codigo, unidade: p.unidade_sigla, detalhes: "", quantidade: "", custo_unit: custo ? unitario(parseNum(custo) * (emb?.fator ?? 1), casasValores) : "", desconto: "", emb, fatorCad: !emb && parseNum(p.fator_compra) > 1 ? parseNum(p.fator_compra) : undefined, controla_lote: p.controla_lote, validade_obrigatoria: p.validade_obrigatoria, ...(p.tipo === "servico" ? marcaDoCodigo(p.codigo) : {}) }]);
  }, "Não foi possível adicionar o item.");
  const carregarDoFornecedor = avisarFalha(async () => {
    if (!forn) return toast("Escolha o fornecedor primeiro.", "erro");
    const r = await api.call(api.client.GET("/produtos/para-compra", { params: { query: { fornecedor_id: forn.id, per_page: 200, ativo: "true" } } }));
    const novos = r.items.filter((p) => !p.possui_variacoes && !linhas.some((l) => l.item_id === p.id));
    alterar(setLinhas)((ls) => [...ls, ...novos.map((p) => ({ item_id: p.id, tipo: "produto" as const, nome: p.nome, codigo: p.codigo, unidade: p.unidade_sigla, detalhes: "", quantidade: "", custo_unit: unitario(p.custo_final), desconto: "" }))]);
    toast(novos.length ? `${novos.length} ${plural(novos.length, "produto", "produtos")} de ${forn.nome} ${plural(novos.length, "carregado", "carregados")}` : "Nenhum produto novo vinculado a este fornecedor.");
  }, "Não foi possível carregar os produtos do fornecedor.");
  const cadastrarFornXML = async () => {
    if (!fornXML) return;
    try {
      const p = await api.call(
        api.client.POST("/fornecedores", { body: { tipo_pessoa: fornXML.documento.length === 11 ? "PF" : "PJ", nome: fornXML.fantasia || fornXML.nome, razao_social: fornXML.nome, documento: fornXML.documento, ie: fornXML.ie } as never }),
      );
      alterar(setForn)({ id: p.id, nome: p.nome });
      setFornXML(null);
      toast("Fornecedor cadastrado");
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível cadastrar."), "erro");
    }
  };
  const set = (i: number, k: keyof Linha, v: string | boolean) => alterar(setLinhas)((ls) => ls.map((l, j) => (j === i ? { ...l, [k]: v } : l)));

  const salvar = async () => {
    if (id && !versao) return;
    if (!forn) {
      setErros({ fornecedor_id: "Escolha o fornecedor." });
      irParaErro();
      return toast("Escolha o fornecedor.", "erro");
    }
    setSalvando(true);
    setErros({});
    setRecusa("");
    const corpo: Schemas["CompraInput"] = {
      versao,
      numero: numero && (editNum || !id) && parseNum(numero) ? parseNum(numero) : undefined,
      fornecedor_id: forn.id,
      ...(confirmaEspera ? { confirmar_fornecedor_em_espera: true } : {}),
      data_emissao: emissao,
      situacao_id: situacao || undefined,
      nfe_numero: nfe,
      nfe_chave: chave,
      comprovante_xml: xmlImportado?.nfe_chave === chave ? xmlImportado.comprovante_xml : undefined,
      centro_custo_id: cc || undefined,
      transportadora_id: transp?.id,
      frete: apiNum(frete),
      frete_soma: freteSoma,
      impostos: apiNum(impostos),
      impostos_soma: impSoma,
      desconto: apiNum(desc),
      desconto_tipo: descTipo,
      itens: linhas.map((l) => ({ n_item_xml: l.n_item_xml, item_id: l.item_id, detalhes: l.detalhes, ...(l.uso_consumo ? { uso_consumo: true } : {}), ...(l.ativo_imobilizado ? { ativo_imobilizado: true } : {}), quantidade: apiNum(l.quantidade), custo_unit: apiNum(l.custo_unit), desconto: apiNum(l.desconto), ...(l.emb ? { embalagem_id: l.emb.id } : l.embalagem ? { em_embalagem: true } : {}), ...(l.controla_lote && l.lote ? { lote: l.lote.lote, validade: l.lote.validade || undefined, fabricacao: l.lote.fabricacao || undefined } : {}) })),
      forma_pagamento: pag,
      condicao_pagamento_id: condicaoId || undefined,
      // com o custo oculto o total da tela é zero: parcela vai em branco, nunca «0,00»
      parcelas: parcelasFinal.map((p) => ({ vencimento: p.vencimento, valor: custoOculto ? "" : apiNum(p.valor), forma: p.forma as "boleto", desconto_pct: p.desconto_pct, desconto_ate: p.desconto_ate })),
      observacoes: obs,
      observacoes_internas: obsInt,
      campos_extras: extras,
      cotacao_id: cotacao,
      ...(!id && conferencia?.pedido_id ? { pedido_origem_id: conferencia.pedido_id } : {}),
    };
    try {
      const c = await comGerente((codigo_gerente) =>
        id
          ? api.call(api.client.PUT(`/${rota}/{id}` as "/compras-produtos/{id}", { params: { path: { id } }, body: { ...corpo, codigo_gerente } }))
          : intencao(corpo, (chave) => api.call(api.client.POST(`/${rota}` as "/compras-produtos", { params: { header: cabecalhoIdempotencia(chave) }, body: { ...corpo, codigo_gerente } }))),
      );
      if (!c) return;
      qc.invalidateQueries({ queryKey: [rota] });
      qc.setQueryData(["compra", c.id], c);
      qc.invalidateQueries({ queryKey: ["posicao"] });
      toast(`Compra nº ${c.numero} salva${c.estoque_lancado ? ` · estoque lançado na ${c.loja_nome}` : ""}`);
      saida.liberar();
      nav({ to: `/estoque/${rota}` });
    } catch (e) {
      if (e instanceof ApiError) {
        setErros(e.fields);
        if (temErrosDeCampo(e)) irParaErro();
        if (ehProblema(e, "aprovacao_necessaria_alteracao")) setRecusa(e.message);
        toast(msgCampos(e), "erro", acaoConflitoDeEdicao(e));
      } else toast("Não foi possível salvar agora.", "erro");
    } finally {
      setSalvando(false);
    }
  };
  useAtalhoSalvar(salvar);

  if (id && erroDoDetalhe(existente)) return <ErroCarregar q={existente} oque="a compra" />;
  if (id && !versao) return <Spinner />;
  if (cadastrandoForn)
    return (
      <Suspense fallback={<Spinner />}>
        {saida.node}
        <PessoaForm
          rota="fornecedores"
          embutido={{
            aoSalvar: (p) => {
              alterar(setForn)({ id: p.id, nome: p.nome });
              setCadastrandoForn(false);
            },
            aoFechar: () => setCadastrandoForn(false),
          }}
        />
      </Suspense>
    );

  // produto ou linha já marcada tem o menu das marcas. Quem não vê o custo só o tem na linha que a API completa com o XML (compra
  // nova, item da nota): nas outras a linha marcada ficaria sem valor e a gravação seria recusada
  const temMenu = (l: Linha, tipo: "produto" | "servico") => (tipo === "produto" || !!l.uso_consumo || !!l.ativo_imobilizado) && (!custoOculto || (!id && !!l.n_item_xml));
  const semValor = custoOculto ? { disabled: true, placeholder: "—", title: OCULTO } : {};
  const tabela = (rows: { l: Linha; i: number }[], tipo: "produto" | "servico") => (
    <div className="table-wrap">
      <table aria-label={tipo === "produto" ? "Produtos" : "Serviços"} className="itab linhas-cartoes">
        <thead>
          <tr>
            <th>{tipo === "produto" ? "Produto" : "Serviço"}</th>
            <th>Detalhes</th>
            <th className="r">Quantidade</th>
            {tipo === "produto" && <th>Un.</th>}
            <th className="r">Valor de custo</th>
            <th className="r">Desconto</th>
            <th className="r">Subtotal</th>
            <ThAcoes rotulo="Remover" />
          </tr>
        </thead>
        <tbody>
          {rows.map(({ l, i }) => (
            <tr key={`${l.item_id}-${idsLinhas.chave(i)}`}>
              <td className="nome" data-label="Item">
                <b>{l.nome}</b>
                <small>
                  {l.codigo}
                  {temMenu(l, tipo) && (
                    <Popover align="left" titulo={l.nome} trigger={gatilhoMais({ soIcone: true, classe: "icon-btn linha-marcar", rotulo: `Mais opções de ${l.nome}`, testid: "linha-marcar" })}>
                      {(close) => (
                        <>
                          {!l.uso_consumo && (
                            <button type="button" className="it" onClick={() => (close(), marcarLinha(i, false))}>
                              Marcar como uso e consumo
                            </button>
                          )}
                          {!l.ativo_imobilizado && (
                            <button type="button" className="it" onClick={() => (close(), marcarLinha(i, true))}>
                              Marcar como ativo imobilizado
                            </button>
                          )}
                        </>
                      )}
                    </Popover>
                  )}
                </small>
                {l.uso_consumo && <small data-testid="linha-uso-consumo" style={{ display: "block" }}>Uso e consumo · sem estoque, só financeiro</small>}
                {l.ativo_imobilizado && <small data-testid="linha-ativo" style={{ display: "block" }}>Ativo imobilizado · sem estoque, só financeiro</small>}
                {l.controla_lote && (
                  <div className="lote-cel">
                    <CamposLote
                      nome={l.nome}
                      valor={l.lote ?? loteVazio()}
                      onChange={(v) => alterar(setLinhas)((ls) => ls.map((x, j) => (j === i ? { ...x, lote: v } : x)))}
                      obrigatorioValidade={l.validade_obrigatoria !== false}
                      erros={{ lote: erros[`itens.${i}.lote`], validade: erros[`itens.${i}.validade`], fabricacao: erros[`itens.${i}.fabricacao`] }}
                    />
                  </div>
                )}
                {tipo === "produto" && (
                  <UnidadeDaCompra
                    l={l}
                    aoEscolher={(e) => alterar(setLinhas)((ls) => ls.map((x, j) => (j === i ? trocarUnidade(x, e) : x)))}
                    aoMarcar={(v) => set(i, "embalagem", v)}
                    aoVoltarParaBase={(base) => alterar(setLinhas)((ls) => ls.map((x, j) => (j === i ? linhaNaBase(x, base) : x)))}
                    erro={erros[`itens.${i}.embalagem_id`]}
                  />
                )}
              </td>
              <td data-label="Detalhes">
                <input className="cell txt" value={l.detalhes} onChange={(e) => set(i, "detalhes", e.target.value)} placeholder="—" aria-label={`Detalhes de ${l.nome}`} />
              </td>
              <td className="r" data-label="Quantidade">
                <input className={`cell num ${erros[`itens.${i}.quantidade`] ? "invalid" : ""}`} inputMode={gerais?.casas_quantidades === 0 ? "numeric" : "decimal"} value={l.quantidade} onChange={(e) => set(i, "quantidade", e.target.value)} aria-label={`Quantidade de ${l.nome}`} />
                {erros[`itens.${i}.quantidade`] && <small className="err">{erros[`itens.${i}.quantidade`]}</small>}
              </td>
              {tipo === "produto" && <td className="muted" data-label="Un.">{l.unidade}</td>}
              <td className="r" data-label="Valor de custo">
                <input className="cell num" inputMode="decimal" value={l.custo_unit} {...semValor} onChange={(e) => set(i, "custo_unit", e.target.value)} onBlur={(e) => e.target.value && set(i, "custo_unit", unitario(e.target.value, casasValores))} aria-label={`Valor de custo de ${l.nome}`} />
              </td>
              <td className="r" data-label="Desconto">
                <input className="cell num" inputMode="decimal" value={l.desconto} onChange={(e) => set(i, "desconto", e.target.value)} placeholder="R$" aria-label={`Desconto de ${l.nome}`} {...semValor} />
              </td>
              <td className="r num" data-label="Subtotal">{custoOculto ? "—" : brl(sub(l))}</td>
              <td>
                <button className="icon-btn rm" onClick={() => alterar(setLinhas)(idsLinhas.remover(linhas, i))} aria-label={`Remover ${l.nome}`}>
                  <Trash className="ic" />
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
  const secProd = (
    <section className="fsec reveal" id="c-prod" key="p">
      <header>
        <h2>Produtos</h2>
        <p>Quantidade e valor de custo de cada item. O desconto é por linha.</p>
        {custoOculto && (
          <p className="muted" role="note" data-testid="custo-oculto">
            Os valores de compra estão ocultos para você. Ao salvar, o que já estava gravado continua; item novo entra com o custo do cadastro ou da nota importada.
          </p>
        )}
        {config.data?.custo_compra === "nao_atualizar" && cfg.tipo === "produto" && (
          <p className="muted" role="note">
            O custo dos produtos não é atualizado por esta compra: a configuração «Valor de custo nas compras» está em «Não atualizar» (Estoque, Configurações).
          </p>
        )}
      </header>
      {prod.length > 0 ? tabela(prod, "produto") : <div className="empty" style={{ padding: 14 }}>Nenhum produto nesta compra</div>}
      <div className="addrow">
        <BuscaItem tipo="produto" uso="compra" onPick={adicionar} />
        {cfg.tipo === "produto" && (
          <button className="btn ghost" onClick={carregarDoFornecedor} type="button">
            Carregar itens do fornecedor
          </button>
        )}
      </div>
      {semVinculo.length > 0 && (
        <div className="note warn" style={{ marginTop: 12, display: "block" }}>
          <b>{contagem(semVinculo.length, "item", "itens")} da nota sem produto no cadastro.</b> Busque o produto correspondente, cadastre como produto novo, ignore (uso e consumo) ou marque como ativo imobilizado (os dois: só financeiro):
          {semVinculo.map((x, k) => (
            <div key={k} style={{ display: "flex", flexWrap: "wrap", gap: 10, alignItems: "center", marginTop: 8, color: "var(--text)" }}>
              <span style={{ flex: 1 }}>
                {x.nome} <small className="muted">· {qtd(x.quantidade)} {x.unidade} × {brl(x.custo_unit)}</small>
              </span>
              <div style={{ display: "flex", flexWrap: "wrap", gap: 8 }}>
                {can("itens.produtos.criar") && (
                  <button type="button" className="btn" disabled={resolvendo !== null} aria-busy={resolvendo === k} onClick={() => cadastrarDaNota(x, k)} data-testid="item-nfe-cadastrar">
                    {resolvendo === k ? "Cadastrando…" : "Cadastrar como produto novo"}
                  </button>
                )}
                <button type="button" className="btn ghost" disabled={resolvendo !== null} onClick={() => ignorarDaNota(x, k)} data-testid="item-nfe-ignorar" title="O item não entra no estoque nem vira produto: só o valor vai para o contas a pagar">
                  Ignorar (uso e consumo)
                </button>
                <button type="button" className="btn ghost" disabled={resolvendo !== null} onClick={() => ignorarDaNota(x, k, true)} data-testid="item-nfe-ativo" title="Bem que a empresa vai usar (máquina, móvel, equipamento): não entra no estoque; só o valor vai para o contas a pagar">
                  Ativo imobilizado
                </button>
              </div>
              <div style={{ width: 260, maxWidth: "100%", minWidth: 0 }} className="addrow">
                <BuscaItem
                  tipo="produto"
                  uso="compra"
                  placeholder="Vincular a…"
                  onPick={(s) => {
                    alterar(setLinhas)((ls) => [...ls, { n_item_xml: x.n_item_xml || undefined, item_id: s.id, tipo: "produto", nome: s.nome, codigo: s.codigo, unidade: s.unidade_sigla, detalhes: "", quantidade: quantidadeEditavel(x.quantidade), custo_unit: unitario(x.custo_unit), desconto: "" }]);
                    setSemVinculo(semVinculo.filter((_, j) => j !== k));
                  }}
                />
              </div>
            </div>
          ))}
        </div>
      )}
      {erros.itens && <small className="err">{erros.itens}</small>}
    </section>
  );
  const secServ = (
    <section className="fsec reveal" id="c-serv" key="s">
      <header>
        <h2>Serviços</h2>
        <p>Busque o serviço e informe a quantidade e o valor de custo.</p>
      </header>
      {serv.length > 0 ? tabela(serv, "servico") : <div className="empty" style={{ padding: 14 }}>Nenhum serviço nesta compra</div>}
      <div className="addrow">
        <BuscaItem tipo="servico" uso="compra" placeholder="Buscar serviço" onPick={adicionar} />
      </div>
    </section>
  );
  const secoes: [string, string, number?][] = [
    ["c-dados", "Dados"],
    ...((cfg.tipo === "produto"
      ? [
          ["c-prod", "Produtos", prod.length],
          ["c-serv", "Serviços", serv.length],
        ]
      : [
          ["c-serv", "Serviços", serv.length],
          ["c-prod", "Produtos", prod.length],
        ]) as [string, string, number][]),
    ["c-transp", "Transporte"],
    ["c-imp", "Impostos e desconto"],
    ["c-pag", "Pagamento"],
    ["c-obs", "Observações"],
  ];
  const money = (label: string, v: string, s: (x: string) => void, err?: string) => (
    <Field label={label} error={err}>
      <div className="money">
        <i>R$</i>
        <Input className="num" inputMode="decimal" value={v} onChange={(e) => s(e.target.value)} onBlur={(e) => e.target.value && s(n2(e.target.value))} aria-label={label} {...semValor} />
      </div>
    </Field>
  );

  return (
    <section className="view-form">
      {saida.node}
      {gerenteNode}
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to={`/estoque/${rota}`} className="back">
              <ArrowLeft className="ic sm" /> {cfg.titulo}
            </Link>
          </div>
          <h1>{id ? `Editar compra nº ${numero}` : `Nova ${cfg.nome}`}</h1>
          <div className="sub">{existente.data?.loja_nome ?? me.data?.loja_atual?.nome}</div>
        </div>
      </div>
      <div className="form-layout">
        <nav className="form-nav reveal" aria-label="Seções">
          {secoes.map(([s, l, n]) => (
            <a key={s} {...linkSecao(s)}>
              {l} {n !== undefined && n > 0 && <Num n={n} className="count" />}
            </a>
          ))}
        </nav>
        <div className="form-body">
          <ErroApoio consultas={[[situacoes, OQUE.situacoes], [centros, OQUE.centros], [configGerais, OQUE.casas]]} />
          {id && recusa && <PedirAlteracao tipo="compra" alvoId={id} recusa={recusa} />}
          <section className="fsec reveal" id="c-dados">
            <header>
              <h2>Dados da compra</h2>
              <p>Número, fornecedor, data de emissão, situação e classificação.</p>
            </header>
            <SeloAssinaturaXML verificacao={xmlImportado?.nfe_chave === chave ? xmlImportado.verificacao_xml : existente.data?.nfe_chave === chave ? existente.data.verificacao_xml : undefined} motivo />
            {conferencia && <ConferenciaNotaFaixa c={conferencia} onTrocar={arquivoXMLLido() && !id ? trocarPedidoConferencia : undefined} />}
            {id && existente.data?.conferencia && <ConferenciaNotaFaixa c={existente.data.conferencia} />}
            {fornXML && (
              <div className="note warn">
                <div style={{ flex: 1 }}>
                  <b>Fornecedor da nota não cadastrado:</b> {fornXML.nome} ({fornXML.documento})
                </div>
                <button className="btn" onClick={cadastrarFornXML}>
                  Cadastrar fornecedor
                </button>
              </div>
            )}
            {forn && <ErroOpcoes q={fornCompra} oque="a situação do fornecedor para compras" />}
            {forn && compraSit !== "liberado" && (
              <div className="note warn" role="alert" data-testid="aviso-fornecedor-compra">
                <div style={{ flex: 1 }}>
                  <b>Fornecedor {compraSit === "bloqueado" ? "bloqueado" : "em espera"} para compras:</b> {fornCompra.data?.compra_motivo || "sem motivo informado"}
                  {fornCompra.data?.compra_libera_em ? ` (até ${dataBRd(fornCompra.data.compra_libera_em)})` : ""}.{" "}
                  {compraSit === "bloqueado" ? "A compra não será gravada: libere o fornecedor no cadastro." : "Dá para gravar depois de confirmar."}
                  {compraSit === "em_espera" && (
                    <label style={{ display: "flex", alignItems: "center", gap: 8, marginTop: 8, minHeight: 44 }}>
                      <input type="checkbox" checked={confirmaEspera} onChange={(e) => setConfirmaEspera(e.target.checked)} data-testid="confirmar-espera" />
                      Comprar mesmo assim
                    </label>
                  )}
                </div>
              </div>
            )}
            <div className="fgrid g4">
              <Field como="div" label="Número" error={erros.numero} hint={editNum || id ? undefined : "Automático"}>
                <div className="inbtn">
                  <Input className="num" value={editNum || id ? numero : previaNum} disabled={!editNum} onChange={(e) => alterar(setNumero)(e.target.value)} aria-label="Número" />
                  <button className="btn" type="button" aria-label="Editar número" onClick={() => (setEditNum(true), !numero && previaNum && alterar(setNumero)(previaNum))}>
                    <PencilSimple className="ic" />
                  </button>
                </div>
              </Field>
              <Field como="div" label="Fornecedor" req span={2} error={erros.fornecedor_id}>
                {forn ? (
                  <CampoEscolhido nome={forn.nome} campo="Fornecedor" rotulo="Trocar fornecedor" onLimpar={() => alterar(setForn)(null)} />
                ) : (
                  <BuscaSelect
                    label="Fornecedor"
                    placeholder="Digite para buscar"
                    buscar={buscarFornecedores}
                    render={(p) => (
                      <>
                        {p.nome}
                        <small>{p.documento_formatado}</small>
                      </>
                    )}
                    onPick={(p) => {
                      alterar(setForn)({ id: p.id, nome: p.nome });
                      // OE-11: condição de pagamento padrão do fornecedor
                      if (!id && !condManual.current) api.call(api.client.GET("/fornecedores/{id}", { params: { path: { id: p.id } } })).then((f) => { if (f.condicao_pagamento_id && condicoes.data?.some((c) => c.id === f.condicao_pagamento_id)) { padraoFeito.current = true; void aplicarCondicao(f.condicao_pagamento_id, "Padrão deste fornecedor"); } }).catch((e) => toast(msgFixa(e, "Não foi possível ler a condição de pagamento do fornecedor. Escolha a condição na lista."), "erro"));
                    }}
                  />
                )}
                {!forn && cfg.tipo === "servico" && can("cadastros.fornecedores.criar") && (
                  <button type="button" className="btn ghost" style={{ marginTop: 6 }} onClick={() => setCadastrandoForn(true)} data-testid="novo-fornecedor">
                    <Plus className="ic" />
                    Novo fornecedor
                  </button>
                )}
              </Field>
              <Field label="Data de emissão" req error={erros.data_emissao}>
                <Input type="date" value={emissao} onChange={(e) => alterar(setEmissao)(e.target.value)} aria-label="Data de emissão" />
              </Field>
              <Field label="Situação" req error={erros.situacao_id}>
                <Select value={situacao} onChange={(e) => alterar(setSituacao)(e.target.value)} options={(situacoes.data ?? []).map((s) => ({ value: s.id, label: s.nome }))} aria-label="Situação" />
                {sitAtual && (
                  <small className="lanca" data-testid="lanca">
                    Ao salvar:{" "}
                    <b>
                      {
                        {
                          nao: "não lança estoque nem financeiro",
                          estoque_financeiro: "lança estoque e contas a pagar",
                          estoque: "lança só o estoque",
                          financeiro: "lança só as contas a pagar",
                        }[sitAtual.lancamento]
                      }
                    </b>
                  </small>
                )}
              </Field>
              <Field label="Número da NF-e" error={erros.nfe_numero}>
                <Input value={nfe} onChange={(e) => alterar(setNfe)(e.target.value)} placeholder="Opcional" aria-label="Número da NF-e" />
              </Field>
              <Field label="Centro de custo" span={2}>
                <Select value={cc} onChange={(e) => alterar(setCc)(e.target.value)} placeholder="Nenhum" options={ativosOuAtual(centros.data, cc).map((c) => ({ value: c.id, label: c.nome }))} aria-label="Centro de custo" />
              </Field>
            </div>
            <CamposExtrasInputs entidade="compra" valores={extras} onChange={alterar(setExtras)} erros={erros} />
          </section>

          {cfg.tipo === "produto" ? [secProd, secServ] : [secServ, secProd]}

          <section className="fsec reveal" id="c-transp">
            <header>
              <h2>Transporte</h2>
              <p>Valor do frete e a transportadora que fez a entrega.</p>
            </header>
            <div className="fgrid g4">
              <Field como="div" label="Transportadora" span={2}>
                {transp ? (
                  <CampoEscolhido nome={transp.nome} campo="Transportadora" rotulo="Trocar transportadora" onLimpar={() => alterar(setTransp)(null)} />
                ) : (
                  <BuscaSelect
                    label="Transportadora"
                    placeholder="Digite para buscar"
                    buscar={buscarTransportadoras}
                    render={(p) => p.nome}
                    onPick={(p) => alterar(setTransp)({ id: p.id, nome: p.nome })}
                  />
                )}
              </Field>
              {money("Valor do frete", frete, alterar(setFrete), erros.frete)}
              <Field como="div" label=" ">
                <label className="ck" style={{ height: 34 }}>
                  <input type="checkbox" checked={freteSoma} disabled={custoOculto} onChange={(e) => alterar(setFreteSoma)(e.target.checked)} /> Somar ao total
                </label>
              </Field>
            </div>
          </section>

          <section className="fsec reveal" id="c-imp">
            <header>
              <h2>Impostos e desconto</h2>
              <p>Somados ou abatidos da soma dos itens; o total aparece no rodapé.</p>
            </header>
            <div className="fgrid g4">
              {money("Impostos", impostos, alterar(setImpostos), erros.impostos)}
              <Field como="div" label=" ">
                <label className="ck" style={{ height: 34 }}>
                  <input type="checkbox" checked={impSoma} disabled={custoOculto} onChange={(e) => alterar(setImpSoma)(e.target.checked)} /> Somar ao total
                </label>
              </Field>
              <Field como="div" label="Desconto" error={erros.desconto}>
                <div style={{ display: "flex", alignItems: "center" }}>
                  <Input className="num" inputMode="decimal" value={desc} onChange={(e) => alterar(setDesc)(e.target.value)} aria-label="Desconto" style={{ flex: 1 }} {...semValor} />
                  <span className="seg-r">
                    <button type="button" aria-pressed={descTipo === "valor"} disabled={custoOculto} onClick={() => alterar(setDescTipo)("valor")}>
                      R$
                    </button>
                    <button type="button" aria-pressed={descTipo === "percentual"} disabled={custoOculto} onClick={() => alterar(setDescTipo)("percentual")}>
                      %
                    </button>
                  </span>
                </div>
              </Field>
            </div>
          </section>

          <section className="fsec reveal" id="c-pag">
            <header>
              <h2>Forma de pagamento</h2>
              <p>À vista ou parcelado; as parcelas viram contas a pagar.</p>
            </header>
            {((condicoes.data?.length ?? 0) > 0 || opcoesFalharam(condicoes)) && (
              <div className="fgrid g4" style={{ marginBottom: 12 }}>
                <Field label="Condição de pagamento" span={2} error={condErro || erros.condicao_pagamento_id} hint={condicaoId ? `${condOrigem ? `${condOrigem}. ` : ""}As parcelas vêm da condição; você ainda pode editar uma a uma.` : "Sem condição, as parcelas são iguais por intervalo, como sempre."}>
                  {condicoes.data && (
                    <Select
                      value={condicaoId}
                      onChange={(e) => {
                        condManual.current = true;
                        alterado.current = true;
                        setTocou(true);
                        void aplicarCondicao(e.target.value);
                      }}
                      placeholder="Sem condição (parcelas iguais)"
                      options={(condicoes.data ?? []).filter((c) => c.ativa || c.id === condicaoId).map((c) => ({ value: c.id, label: c.nome }))}
                      aria-label="Condição de pagamento"
                      data-testid="condicao-pagamento"
                    />
                  )}
                  <ErroCondicoes />
                </Field>
              </div>
            )}
            <div className="type-pick" style={{ gridTemplateColumns: "repeat(2, minmax(0, 1fr))", maxWidth: 560 }} role="radiogroup" aria-label="Forma de pagamento" {...radiosTeclado()}>
              <button type="button" role="radio" aria-checked={pag === "avista"} onClick={() => alterar(setPag)("avista")}>
                <DownloadSimple className="ic" />
                <b>À vista</b>
                <small>Uma conta a pagar no vencimento</small>
              </button>
              <button type="button" role="radio" aria-checked={pag === "parcelado"} onClick={() => alterar(setPag)("parcelado")}>
                <ShoppingCart className="ic" />
                <b>Parcelado</b>
                <small>Divide o total em várias contas</small>
              </button>
            </div>
            <div className="fgrid g4">
              {pag === "parcelado" && (
                <Field label="Parcelas">
                  <input className="num" value={nParc} onChange={(e) => (alterar(setNParc)(e.target.value), alterar(setParcelas)(null), alterar(setCondicaoId)(""))} aria-label="Parcelas" />
                </Field>
              )}
              <Field label={pag === "parcelado" ? "1º vencimento" : "Vencimento"}>
                <input type="date" value={venc} onChange={(e) => (alterar(setVenc)(e.target.value), alterar(setParcelas)(null), alterar(setCondicaoId)(""), setDescAvista(null))} aria-label="Vencimento" />
              </Field>
              {pag === "parcelado" && (
                <Field label="Intervalo (dias)">
                  <input className="num" value={intervalo} onChange={(e) => (alterar(setIntervalo)(e.target.value), alterar(setParcelas)(null), alterar(setCondicaoId)(""))} aria-label="Intervalo" />
                </Field>
              )}
              <Field label="Forma">
                <Select
                  value={forma}
                  onChange={(e) => (alterar(setForma)(e.target.value), alterar(setParcelas)(condicaoId && parcelas ? parcelas.map((x) => ({ ...x, forma: e.target.value })) : null))}
                  options={[
                    { value: "boleto", label: "Boleto" },
                    { value: "pix", label: "Pix" },
                    { value: "transferencia", label: "Transferência" },
                    { value: "dinheiro", label: "Dinheiro" },
                    { value: "cartao", label: "Cartão" },
                    { value: "cheque", label: "Cheque" },
                  ]}
                  aria-label="Forma"
                />
              </Field>
            </div>
            {pag === "parcelado" && (
              <div className="table-wrap" style={{ marginTop: 12 }}>
                <table aria-label="Parcelas do pagamento" className="itab linhas-cartoes">
                  <thead>
                    <tr>
                      <th>Parcela</th>
                      <th>Vencimento</th>
                      <th className="r">Valor</th>
                      {temDesc && <th>Desconto se pagar</th>}
                    </tr>
                  </thead>
                  <tbody>
                    {parcelasFinal.map((p, k) => (
                      <tr key={k}>
                        <td data-label="Parcela">
                          {k + 1}/{parcelasFinal.length}
                        </td>
                        <td data-label="Vencimento">
                          <input type="date" className="cell" style={{ width: 150, textAlign: "left" }} value={p.vencimento} onChange={(e) => ((editouParc.current = true), alterar(setParcelas)(parcelasFinal.map((x, j) => (j === k ? { ...x, vencimento: e.target.value, ...(x.desconto_ate && x.desconto_ate > e.target.value ? { desconto_ate: e.target.value } : {}) } : x))))} aria-label={`Vencimento da parcela ${k + 1}`} />
                        </td>
                        <td className="r" data-label="Valor">
                          <input className="cell num" value={p.valor} onChange={(e) => ((editouParc.current = true), alterar(setParcelas)(parcelasFinal.map((x, j) => (j === k ? { ...x, valor: e.target.value } : x))))} aria-label={`Valor da parcela ${k + 1}`} {...semValor} />
                        </td>
                        {temDesc && (
                          <td data-label="Desconto se pagar" className="muted">
                            {descontoTexto(p.desconto_pct, p.desconto_ate)}
                          </td>
                        )}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
            {(erros.parcelas || (!custoOculto && Math.abs(somaParc - total) > 0.009)) && (
              <small className="err" style={{ display: "block", marginTop: 8 }}>
                {erros.parcelas ?? `A soma das parcelas (${brl(somaParc)}) é diferente do total (${brl(total)}).`}{" "}
                <button className="btn ghost" style={{ height: 24 }} onClick={() => {
                  alterado.current = true;
                  setTocou(true);
                  if (condicaoId) void aplicarCondicao(condicaoId, condOrigem);
                  else setParcelas(null);
                }}>
                  Recalcular
                </button>
              </small>
            )}
          </section>

          <section className="fsec reveal" id="c-obs">
            <header>
              <h2>Observações</h2>
              <p>O que sai impresso na compra e o que fica só para uso interno.</p>
            </header>
            <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr" }}>
              <Field label="Observações">
                <textarea rows={3} value={obs} onChange={(e) => alterar(setObs)(e.target.value)} placeholder="Sai impressa na compra" />
              </Field>
              <Field label="Observações internas">
                <textarea rows={3} value={obsInt} onChange={(e) => alterar(setObsInt)(e.target.value)} placeholder="Uso interno, não sai na impressão" />
              </Field>
            </div>
          </section>
        </div>
      </div>
      <div className="savebar">
        <span className="muted">
          {Object.keys(erros).length ? (
            <span style={{ color: "var(--danger)" }}>Confira os campos destacados</span>
          ) : (
            <>
              {linhas.length} itens{!custoOculto && ` · itens ${brl(totalItens)}`}
            </>
          )}
        </span>
        <div className="actions">
          <span className="muted" style={{ alignSelf: "center", fontSize: 12 }}>
            Valor total
          </span>
          <b className="num" style={{ fontSize: 20, alignSelf: "center", marginRight: 8 }} data-testid="total-compra" title={custoOculto ? OCULTO : undefined}>
            {custoOculto ? "—" : brl(total)}
          </b>
          <Link to={`/estoque/${rota}`} className="btn ghost">
            Cancelar
          </Link>
          <button className="btn primary" onClick={salvar} disabled={salvando || linhas.length === 0} data-testid="salvar-compra">
            {salvando ? "Salvando…" : "Salvar compra"} <span className="kbd">Ctrl S</span>
          </button>
        </div>
      </div>
    </section>
  );
}
