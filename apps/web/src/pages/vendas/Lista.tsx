import { usePrefLocal } from "../../lib/prefs-local";
import { RodapePaginacao } from "../../ui/Paginacao";
import { OQUE } from "../../lib/nomes-apoio";
import { imprimirDocumento } from "../../lib/documentos";
import { CarregarMais, TabelaResponsiva, type ColunaResponsiva, col5Cel } from "../../ui/ListaCartoes";
import { useListaPaginada } from "../../lib/useListaPaginada";
import { type Schemas } from "@nitrous/api-client";
import { ArrowsClockwise, ArrowsDownUp, Columns, Copy, CreditCard, DotsThreeVertical, DownloadSimple, Envelope, Export, Eye, FileXls, Funnel, Gift, LinkSimple, PencilSimple, Plus, Printer, Receipt, Rows, ShoppingCart, Trash, WhatsappLogo, Wrench, X } from "@phosphor-icons/react";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy, Suspense, useCallback, useState } from "react";
import { useModoUI } from "../../shell/modo-ui";
import { useVisaoPedidos } from "./quadro-visao";
import { doEndereco, periodoDoEndereco } from "../../lib/filtro-endereco";
import { avisoPopupBloqueado, brl, iniciaisAttrs } from "../../lib/format";
import { api, useCan, useMe, usePodeImprimir } from "../../lib/session";
import { Brl, Popover, Select, Spinner, useToast, ThAcoes } from "../../ui/ui";
import { gatilhoMais } from "../../ui/GatilhoMais";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio } from "../../ui/ErroCarregar";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { JanelasDoLote } from "./JanelasDoPedido";
import { COLUNAS_PADRAO, consultaDaLista, estadoDaVisao, FILTROS_VAZIOS, filtrosAtivos, lojaDoFiltro, nomearEscolhidos, visaoDaLista } from "./filtrosDaLista";
import { CampoLoja, CamposDaBusca, CamposDeValor, CampoVendedor, ErroDosCamposExtras } from "./CamposDaBusca";
import { AtividadeCel, BotaoPrevia, COLUNAS_HOJE, COLUNAS_NOVAS, EntregaCel, MargemCel, NOVAS, novaDaEtapa, NotaCel, NumeroComPrevia, OrigemCel, PagamentoCel, PreviaRapida, SeletorColunas, temValidade, ValidadeCel, vazio, type AlvoPrevia, type ColNova } from "./ListaColunas";
import { dataBRd, ETAPA, periodoDoMes, PeriodoPicker, SituacaoSelo, useCanais, useMotivosPerda, useSituacoesPedido, VazioPeriodo, VendasTabs, useConfigVendas, type Etapa, type Periodo } from "./comum";
import { useCentros } from "../../lib/listas-apoio";
import { useDebouncedValor } from "../../lib/debounce";
import { useAtalhosLista } from "../../lib/atalhos";
import { useReiniciarAoTrocar } from "../../lib/useReiniciarAoTrocar";
import { useAcoesDaLinha, useAcoesEmLote, useEmitirNotaDaVenda, useExportarPedidos, useVerNoFinanceiroDaVenda, type Acao } from "./acoesDaVenda";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";

type Resumo = Schemas["PedidoResumo"];
const Quadro = lazy(() => import("./Quadro"));
const ListaDoCelular = lazy(() => import("./celular/ListaDoCelular"));
// UX-04: o menu de visões salvas só é baixado com a lista aberta (o bundle inicial tem teto).
const VisoesMenu = lazy(() => import("../../ui/VisoesMenu"));
const COLUNAS = { ...COLUNAS_HOJE, ...Object.fromEntries(NOVAS.map((c) => [c, COLUNAS_NOVAS[c].l])) } as Record<keyof typeof COLUNAS_HOJE | ColNova, string>;
type Col = keyof typeof COLUNAS;
/** Ordem das colunas na tabela: as de hoje, como sempre, e as novas depois. */
const ORDEM: Col[] = ["numero", "nfe", "cliente", "data", "entrega", "situacao", "vendedor", "loja", "valor", ...NOVAS];
const PADRAO = COLUNAS_PADRAO as Col[];

/** No celular as mesmas listas têm outra apresentação (CEL-06), baixada só lá. */
export function PedidosLista({ etapa }: { etapa: Etapa }) {
  return useModoUI() === "celular" ? (
    <Suspense fallback={<Spinner />}>
      <ListaDoCelular key={etapa} etapa={etapa} />
    </Suspense>
  ) : (
    <ListaDeMesa etapa={etapa} />
  );
}

function ListaDeMesa({ etapa }: { etapa: Etapa }) {
  const E = ETAPA[etapa];
  const can = useCan();
  const podeImp = usePodeImprimir()(etapa === "venda" ? "vendas.vendas" : "vendas.orcamentos");
  // erro-silencioso: só o botão «Cupom de presente»; sem a configuração ele não aparece
  const presente = !!useConfigVendas().data?.cupom_presente && etapa === "venda";
  const podeEnviar = can(`${E.perm}.editar`); // SEG-45: enviar ao cliente exige editar (o service confere o mesmo)
  const toast = useToast();
  const nav = useNavigate();
  const emitirNota = useEmitirNotaDaVenda();
  const verNoFinanceiro = useVerNoFinanceiroDaVenda();
  const situacoes = useSituacoesPedido(etapa);
  const canais = useCanais();
  const [visao, setVisao] = useVisaoPedidos(etapa);
  const modoUI = useModoUI();
  const motivos = useMotivosPerda();
  const centros = useCentros({ retry: false });
  // CEL-03: o Início do celular chega com ?de=&ate= e, se for o caso, &loja=; a visão padrão não passa por cima do pedido
  const [periodoPedido] = useState(() => periodoDoEndereco());
  const [periodo, setPeriodo] = useState<Periodo>(() => periodoPedido ?? periodoDoMes());
  const [q, setQ] = useState("");
  const busca = useDebouncedValor(q, 250);
  const [sit, setSit] = useState("");
  const [avancada, setAvancada] = useState(false);
  const [fPedido, setF] = useState(() => ({ ...FILTROS_VAZIOS, loja_id: doEndereco("loja"), vendedor_id: doEndereco("vendedor") }));
  const f = lojaDoFiltro(fPedido, useMe().data?.lojas.length ?? 0);
  const [cliente, setCliente] = useState<{ id: string; nome: string } | null>(null);
  const [item, setItem] = useState<{ id: string; nome: string } | null>(null);
  const [sel, setSel] = useState<string[]>([]);
  const limparSelecao = useCallback(() => setSel([]), []);
  const acoes = useAcoesEmLote(etapa, sel, limparSelecao);
  const { confirm, node, excluir, enviar, imprimir } = acoes;
  const chaveCols = `colunas-${etapa}`;
  // colunas pessoais (guardadas no aparelho); as de uma visão salva ficam à parte e não as sobrescrevem
  const [colsPessoais, setColsPessoais] = usePrefLocal<Col[]>(chaveCols, PADRAO, (v): v is Col[] => Array.isArray(v));
  const [colsVisao, setColsVisao] = useState<Col[] | null>(null);
  const cols = colsVisao ?? colsPessoais;
  const setCols = (v: Col[]) => (colsVisao ? setColsVisao(v) : setColsPessoais(v));
  const podeCusto = can("relatorios.custos.ver");
  const [previa, setPrevia] = useState<AlvoPrevia | null>(null);
  const fecharPrevia = useCallback(() => setPrevia(null), []);
  useReiniciarAoTrocar(etapa, () => setPrevia(null));
  // «N» abre o novo; com uma janela aberta por cima, não (DUP-120, PENDENCIAS)
  useAtalhosLista({ novo: can(`${E.perm}.criar`) ? () => nav({ to: `${E.rota}/novo` }) : undefined });
  const estado = { periodo, q, sit, f, cliente, item };
  const query = consultaDaLista(estado, busca);
  // com «Todas as lojas» cada número é de uma loja (a numeração se repete entre elas): a coluna «Loja» aparece sempre
  const todasAsLojas = f.loja_id === "todas";
  const mostrar = (c: Col) => (cols.includes(c) || (c === "loja" && todasAsLojas)) && (c !== "nfe" || etapa === "venda") && !(c in COLUNAS_NOVAS && (!novaDaEtapa(c as ColNova, etapa) || (c === "margem" && !podeCusto)));
  // Só a coluna ligada vira consulta extra na API (a lista de hoje não paga pelas novas; a validade já vem no resumo).
  // O quadro e a planilha não usam essas colunas, então não as pedem.
  const extra = (["nfe", "pagamento", "separacao", "origem", "itens", "margem", "atividade"] as Col[]).filter(mostrar).join(",");
  const consulta = { ...query, colunas: (visao === "lista" && extra) || undefined };
  const lista = useListaPaginada([E.api, consulta], (page, per_page) => api.call(api.client.GET(E.api as "/vendas", { params: { query: { ...consulta, page, per_page } } })));
  const itens = lista.data?.items ?? [];
  const c5 = (id: Col, base = "") => col5Cel(1 + ORDEM.filter(mostrar).indexOf(id), base); // 5ª célula da linha (UI-08)
  const temNovas = NOVAS.some(mostrar);
  // tablet: o que não vira coluna desce para uma linha sob «Nº»; com as colunas novas ou a nota preenchida é coisa demais
  // para aquela coluna estreita (e em fonte mono), então a linha vai para a do cliente
  const secNoCliente = temNovas || (mostrar("nfe") && itens.some((r) => r.notas?.length));
  const abrirPrevia = (r: Resumo) => setPrevia({ id: r.id, numero: r.numero, el: null, teclado: false });
  // visões salvas: filtros (todos em texto), colunas e período; sem visão escolhida nada muda
  const captarVisao = () => visaoDaLista(estado, cols);
  const aplicarVisao = (v: { filtros: Record<string, string>; colunas: string[] } | null) => {
    const novo = estadoDaVisao(v?.filtros ?? {});
    setQ(novo.q);
    setSit(novo.sit);
    setPeriodo(novo.periodo);
    setF(novo.f);
    setCliente(novo.cliente);
    setItem(novo.item);
    nomearEscolhidos(novo, (campo, id, nome) => (campo === "cliente" ? setCliente : setItem)((x) => (x?.id === id ? { id, nome } : x)));
    const validas = (v?.colunas ?? []).filter((c): c is Col => c in COLUNAS);
    setColsVisao(validas.length ? validas : null);
  };
  const { trocar, gerarVenda, copiar, whatsapp, copiarLink } = useAcoesDaLinha(etapa, confirm);
  const { exportar, exportando } = useExportarPedidos(etapa, query);
  const ativos = filtrosAtivos(estado);
  const novoBtn = can(`${E.perm}.criar`) && (
    <Link to={`${E.rota}/novo`} className="btn primary" data-testid={`novo-${etapa}`}>
      <Plus className="ic" />
      {etapa === "venda" ? "Nova venda" : "Novo orçamento"} <span className="kbd">N</span>
    </Link>
  );

  const itemDeLote = (x: Acao, close: () => void) => (
    <button key={x.id} className="it" style={x.perigo ? { color: "var(--danger)" } : undefined} onClick={() => (close(), x.aoTocar())} data-testid={x.testid}>
      <x.icone className="ic" />
      {x.rotulo}
    </button>
  );
  const menuLote = (close: () => void) => (
    <>
      {sel.length === 0 && <div className="it muted" style={{ cursor: "default" }}>Selecione na lista para ações em lote</div>}
      {acoes.verLote && itemDeLote(acoes.verLote, close)}
      {acoes.marcados.map((x) => itemDeLote(x, close))}
      <div className="sep" />
      {can(`${E.perm}.exportar`) && (
        <button className="it" onClick={() => (close(), void exportar())} aria-disabled={exportando || undefined}>
          <Export className="ic" />
          {exportando ? "Exportando…" : "Exportar planilha"}
        </button>
      )}
      {acoes.excluirMarcados && itemDeLote(acoes.excluirMarcados, close)}
    </>
  );

  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Vendas</div>
          <h1>{E.plural}</h1>
        </div>
        <div className="actions">
          {can(`${E.perm}.importar`) && (
            <Link to={`${E.rota}/importar`} className="btn ghost" data-testid="importar-pedidos">
              <FileXls className="ic" />
              Importar planilha
            </Link>
          )}
          <Popover
            align="right"
            trigger={gatilhoMais({ contagem: sel.length })}
          >
            {menuLote}
          </Popover>
          <SeletorColunas etapa={etapa} cols={cols} setCols={(c) => setCols(c as Col[])} padrao={PADRAO} podeCusto={podeCusto} />
          <PeriodoPicker valor={periodo} onChange={setPeriodo} proximo />
          {novoBtn}
          {etapa === "venda" && can("vendas.vendas.criar") && (
            <Link to="/vendas/novo-servico" className="btn">
              <Wrench className="ic" />
              Venda de serviço
            </Link>
          )}
        </div>
      </div>
      <VendasTabs />
      {(lista.data?.situacoes.length ?? 0) > 0 && (
        <div className="sit-resumo reveal" role="group" aria-label="Resumo por situação">
          {(lista.data?.situacoes ?? []).map((s) => (
            <button key={s.situacao_id} aria-pressed={sit === s.situacao_id} onClick={() => setSit(sit === s.situacao_id ? "" : s.situacao_id)}>
              <span className={`sit-${s.cor}`} style={{ background: "none" }}>
                <i className="sit-dot" />
                {s.nome}
              </span>
              <b className="num"><Brl v={s.total} /></b>
              <small>{s.quantidade} {s.quantidade === 1 ? E.nome : E.plural.toLowerCase()}</small>
            </button>
          ))}
        </div>
      )}
      <div className="toolbar reveal">
        <CampoBusca
          valor={q} aoMudar={setQ} rotulo={`Buscar ${E.nome}`} placeholder="Cliente, CPF/CNPJ ou número"
          sugestoes={{
            buscar: async (t, signal) => (await api.call(api.client.GET(E.api as "/vendas", { params: { query: { ...query, q: t, page: 1, per_page: MAX_SUGESTOES } }, signal }))).items ?? [],
            linha: (r) => ({
              titulo: `${etapa === "venda" ? "Venda" : "Orçamento"} nº ${r.numero} · ${r.cliente_nome}`,
              detalhe: [todasAsLojas && r.loja_nome, dataBRd(r.data), r.situacao.nome, r.cliente_fantasia !== r.cliente_nome && r.cliente_fantasia].filter(Boolean).join(" · "),
              colunas: [{ titulo: "Total", valor: brl(r.total) }],
            }),
            abrir: (r) => nav({ to: `${E.rota}/$id`, params: { id: r.id } }),
          }}
        />
        <Select value={sit} onChange={(e) => setSit(e.target.value)} placeholder="Todas as situações" options={(situacoes.data ?? []).map((s) => ({ value: s.id, label: s.nome + (s.exibir_listagem ? "" : " (oculta)") }))} aria-label="Situação" style={{ width: 200 }} />
        <button className={`chip ${ativos ? "on" : ""}`} onClick={() => setAvancada(!avancada)} aria-expanded={avancada}>
          <Funnel className="ic" />
          Busca avançada{ativos > 0 && `: ${ativos}`}
        </button>
        <Suspense fallback={null}>
          <VisoesMenu key={etapa} tela={etapa === "venda" ? "vendas" : "orcamentos"} captar={captarVisao} aplicar={aplicarVisao} retomada={periodoPedido ? { id: null } : undefined} />
        </Suspense>
        <div className="seg visao" role="group" aria-label="Visão">
          <button aria-label="Lista" aria-pressed={visao === "lista"} onClick={() => setVisao("lista")} data-testid="visao-lista">
            <Rows className="ic" />
            <span className="lb2">Lista</span>
          </button>
          <button aria-label="Quadro" aria-pressed={visao === "quadro"} onClick={() => setVisao("quadro")} data-testid="visao-quadro">
            <Columns className="ic" />
            <span className="lb2">Quadro</span>
          </button>
        </div>
      </div>
      {/* UX-48: situações, canais, motivos de perda e centros de custo alimentam os filtros: uma faixa só para o conjunto (os motivos só no orçamento) */}
      <ErroApoio consultas={[[situacoes, OQUE.situacoes], [canais, OQUE.canais], ...(etapa === "orcamento" ? [[motivos, OQUE.motivosPerda] as const] : []), [centros, OQUE.centros]]} />
      {avancada && (
        <section className="fsec reveal" style={{ marginBottom: 14 }}>
          <div className="fgrid g4">
            <CamposDaBusca etapa={etapa} f={f} aoMudar={setF} cliente={cliente} aoEscolherCliente={setCliente} item={item} aoEscolherItem={setItem} campoLoja={<CampoLoja f={f} aoMudar={(v) => (setF(v), setSel([]))} />} />
            {/* filtros que a tela do celular tem: aqui só aparecem quando uma visão salva os traz, para nada filtrar escondido */}
            {(f.vendedor_id || f.valor_de || f.valor_ate) && (
              <>
                <CampoVendedor f={f} aoMudar={setF} />
                <CamposDeValor f={f} aoMudar={setF} />
              </>
            )}
          </div>
          <ErroDosCamposExtras etapa={etapa} />
          <div style={{ display: "flex", justifyContent: "flex-end", marginTop: 10 }}>
            <button
              className="btn ghost"
              onClick={() => {
                setF(FILTROS_VAZIOS);
                setCliente(null);
                setItem(null);
              }}
            >
              <X className="ic" />
              Limpar filtros
            </button>
          </div>
        </section>
      )}
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque={`${E.artigo}s ${E.plural.toLowerCase()}`}
        vazio={itens.length === 0 ? <VazioPeriodo periodo={periodo} ultimoEm={lista.data?.ultimo_em} oque={E.nome} artigo={E.artigo} onVer={setPeriodo} icon={etapa === "venda" ? <ShoppingCart className="ic" /> : <Receipt className="ic" />} acao={novoBtn} /> : null}
      >
        {visao === "quadro" ? (
          <>
            <Suspense fallback={<Spinner />}>
              <Quadro etapa={etapa} mostrarLoja={todasAsLojas} itens={itens} total={lista.data?.total ?? itens.length} situacoes={situacoes.data ?? []} sitFiltro={sit} trocar={trocar} podeEditar={can(`${E.perm}.editar`)} />
            </Suspense>
            {/* o Quadro já avisa «Mostrando N de TOTAL» (quadro-nota); o aviso do CarregarMais repetiria */}
            <CarregarMais lista={lista} avisarCorte={false} />
          </>
        ) : (
          <>
            <TabelaResponsiva rotulo={E.plural} className={`table-wrap reveal${temNovas ? " com-novas" : ""}`} paginada total={lista.data?.total} reiniciar={JSON.stringify(query)} lote={{ quantidade: sel.length, limpar: () => setSel([]), acoes: (
              <Popover
                align="right"
                trigger={gatilhoMais({ rotulo: "Ações", testid: "lote-acoes", classe: "btn" })}
              >
                {menuLote}
              </Popover>
            ) }} colunas={[{ id: "selecao", label: "Seleção", prioridade: 1, papel: "selecao" }, ...ORDEM.filter(mostrar).map(id => ({ id, label: COLUNAS[id], prioridade: (id in COLUNAS_NOVAS ? 3 : ["numero", "cliente", "situacao", "valor"].includes(id) ? 1 : id === "data" || !PADRAO.includes(id) ? 2 : 3) as 1 | 2 | 3, semCartao: id in COLUNAS_NOVAS, principal: secNoCliente && id === "cliente" })), { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" }] satisfies ColunaResponsiva[]}>
              <table>
                <thead>
                  <tr>
                    <th style={{ width: 36 }}>
                      <input type="checkbox" aria-label="Selecionar todos" checked={sel.length === itens.length} onChange={(e) => setSel(e.target.checked ? itens.map((c) => c.id) : [])} />
                    </th>
                    {mostrar("numero") && <th className={c5("numero")}>Nº</th>}
                    {mostrar("nfe") && <th className={c5("nfe")}>NF-e</th>}
                    {mostrar("cliente") && <th className={c5("cliente")}>Cliente</th>}
                    {mostrar("data") && <th className={c5("data")}>Data</th>}
                    {mostrar("entrega") && <th className={c5("entrega")}>Entrega</th>}
                    {mostrar("situacao") && <th className={c5("situacao")}>Situação</th>}
                    {mostrar("vendedor") && <th className={c5("vendedor")}>Vendedor</th>}
                    {mostrar("loja") && <th className={c5("loja")}>Loja</th>}
                    {mostrar("valor") && <th className={c5("valor", "r")}>Valor</th>}
                    {NOVAS.filter(mostrar).map((c) => (
                      <th key={c} className={c5(c, `nova${c === "itens" || c === "margem" ? " r" : ""}`)}>
                        {COLUNAS[c]}
                      </th>
                    ))}
                    <ThAcoes />
                  </tr>
                </thead>
                <tbody>
                  {itens.map((r, k) => {
                    const daLoja = todasAsLojas ? `, loja ${r.loja_nome}` : ""; // o número se repete entre as lojas
                    return (
                    <tr key={r.id} style={{ ["--i" as string]: k }} className={sel.includes(r.id) ? "sel" : ""} {...linhaClicavel(() => nav({ to: `${E.rota}/$id`, params: { id: r.id } }), { href: `${E.rota}/${r.id}` })} data-testid={`linha-${etapa}`}>
                      <td>
                        <input type="checkbox" aria-label={`Selecionar nº ${r.numero}${daLoja}`} checked={sel.includes(r.id)} onChange={(e) => setSel(e.target.checked ? [...sel, r.id] : sel.filter((x) => x !== r.id))} />
                      </td>
                      {mostrar("numero") && (
                        <td className={c5("numero", "mono")}>
                          <NumeroComPrevia id={r.id} numero={r.numero} href={`${E.rota}/${r.id}`} aoAbrir={setPrevia} />
                          {modoUI === "tablet" && <BotaoPrevia numero={r.numero} aoAbrir={() => abrirPrevia(r)} />}
                          {r.importado && <span className="pill-t" data-testid="selo-importado" title="Importado de planilha: histórico, sem estoque nem financeiro">importado</span>}
                          {etapa === "orcamento" && r.etapa === "venda" && <span className="conv">→ venda {r.numero_venda}</span>}
                        </td>
                      )}
                      {mostrar("nfe") && <td className={c5("nfe")}>{r.notas?.length ? <NotaCel notas={r.notas} podeVer={can("fiscal.notas.ver")} /> : vazio}</td>}
                      {mostrar("cliente") && (
                        <td className={c5("cliente")}>
                          <div className="cell-name" {...iniciaisAttrs(r.cliente_nome || "Consumidor")}>
                            <b>{r.cliente_nome || "Consumidor"}</b>
                            {r.cliente_fantasia && r.cliente_fantasia !== r.cliente_nome && <small>{r.cliente_fantasia}</small>}
                          </div>
                        </td>
                      )}
                      {mostrar("data") && <td className={c5("data")}>{dataBRd(r.data)}</td>}
                      {mostrar("entrega") && <td className={c5("entrega")}>{r.prazo_entrega ? dataBRd(r.prazo_entrega) : <span className="muted">—</span>}</td>}
                      {mostrar("situacao") && (
                        <td className={c5("situacao")}>
                          <SituacaoSelo s={r.situacao} />
                          {r.assinatura_pendente && <span className="pill-t" data-testid="selo-assinatura">Aguardando assinatura</span>}
                          {etapa === "orcamento" && r.vencido && <span className="pill-t vencido" data-testid="selo-vencido">Vencido</span>}
                          {r.tipo === "servico" && etapa === "venda" && <span className="pill-t">serviço</span>}
                        </td>
                      )}
                      {mostrar("vendedor") && <td className={c5("vendedor")}>{r.vendedor_nome || <span className="muted">—</span>}</td>}
                      {/* com «Todas as lojas» a coluna é obrigatória: um nome comprido quebra a linha em vez de empurrar o «Valor» para fora */}
                      {mostrar("loja") && <td className={c5("loja")}>{todasAsLojas ? <span style={{ display: "inline-block", maxWidth: "18ch", whiteSpace: "normal", overflowWrap: "break-word" }}>{r.loja_nome}</span> : r.loja_nome}</td>}
                      {mostrar("valor") && <td className={c5("valor", "r num")}>{brl(r.total)}</td>}
                      {mostrar("pagamento") && <td className={c5("pagamento", "c2")}>{r.pagamento ? <PagamentoCel p={r.pagamento} /> : vazio}</td>}
                      {mostrar("separacao") && <td className={c5("separacao", "c2")}>{r.entrega ? <EntregaCel e={r.entrega} /> : vazio}</td>}
                      {mostrar("validade") && <td className={c5("validade", "c2")}>{temValidade(r) ? <ValidadeCel r={r} /> : vazio}</td>}
                      {mostrar("origem") && <td className={c5("origem", "c2")}>{r.canal_nome ? <OrigemCel nome={r.canal_nome} canal={r.canal_origem} /> : vazio}</td>}
                      {mostrar("itens") && <td className={c5("itens", "r num")}>{r.itens_qtd ?? vazio}</td>}
                      {mostrar("margem") && <td className={c5("margem", "r num")}>{r.margem_pct ? <MargemCel pct={r.margem_pct} /> : vazio}</td>}
                      {mostrar("atividade") && <td className={c5("atividade", "c2")}>{r.atividade ? <AtividadeCel a={r.atividade} /> : vazio}</td>}
                      <td>
                        <div className="row-act">
                          {can(`${E.perm}.editar`) && r.situacao.permite_edicao && !(etapa === "orcamento" && r.etapa === "venda") && (
                            <Link to={`${E.rota}/$id/editar`} params={{ id: r.id }} className="icon-btn" aria-label={`Editar nº ${r.numero}${daLoja}`}>
                              <PencilSimple className="ic" />
                            </Link>
                          )}
                          <Popover
                            align="right"
                            className="pop"
                            trigger={({ toggle, ref, open }) => (
                              <button ref={ref} className="icon-btn" onClick={toggle} aria-expanded={open} aria-label={`Ações do nº ${r.numero}${daLoja}`}>
                                <DotsThreeVertical className="ic" />
                              </button>
                            )}
                          >
                            {(close) => (
                              <>
                                <Link to={`${E.rota}/$id`} params={{ id: r.id }} className="it" onClick={close}>
                                  <Eye className="ic" />
                                  {etapa === "orcamento" ? "Ver proposta" : "Ver venda"}
                                </Link>
                                {can(`${E.perm}.editar`) && !(etapa === "orcamento" && r.etapa === "venda") && (
                                  <div className="it" style={{ cursor: "default", display: "block" }}>
                                    <small className="muted" style={{ display: "block", marginBottom: 4 }}>
                                      <ArrowsClockwise className="ic sm" /> Alterar situação
                                    </small>
                                    <select value={r.situacao.id} onChange={(e) => (close(), trocar(r, e.target.value))} aria-label={`Situação do nº ${r.numero}${daLoja}`} style={{ width: "100%" }}>
                                      {(situacoes.data ?? []).map((s) => (
                                        <option key={s.id} value={s.id}>
                                          {s.nome}
                                        </option>
                                      ))}
                                    </select>
                                  </div>
                                )}
                                {etapa === "orcamento" && r.etapa === "orcamento" && can("vendas.vendas.criar") && (
                                  <button className="it" onClick={() => (close(), gerarVenda(r.id, r.importado))}>
                                    <ShoppingCart className="ic" />
                                    Gerar venda
                                  </button>
                                )}
                                {etapa === "orcamento" && r.etapa === "venda" && (
                                  <Link to="/vendas/$id" params={{ id: r.id }} className="it" onClick={close}>
                                    <ShoppingCart className="ic" />
                                    Abrir a venda nº {r.numero_venda}
                                  </Link>
                                )}
                                {can(`${E.perm}.criar`) && (
                                  <button className="it" onClick={() => (close(), copiar(r))}>
                                    <Copy className="ic" />
                                    Gerar cópia
                                  </button>
                                )}
                                {etapa === "venda" && can("fiscal.notas.criar") && (
                                  <button className="it" onClick={() => (close(), void emitirNota(r.id))} data-testid="emitir-nota-linha">
                                    <DownloadSimple className="ic" />
                                    Emitir nota
                                  </button>
                                )}
                                {etapa === "venda" && can("financeiro.receber.ver") && (
                                  <button className="it" onClick={() => (close(), verNoFinanceiro(r.id, r.situacao.lanca_financeiro))} data-testid="ver-no-financeiro-linha">
                                    <CreditCard className="ic" />
                                    Ver no financeiro
                                  </button>
                                )}
                                {etapa === "venda" && can("vendas.devolucoes.criar") && (
                                  <button className="it" onClick={() => (close(), nav({ to: "/vendas/devolucoes/nova", search: { venda: r.numero } as never }))} data-testid="gerar-devolucao">
                                    <ArrowsDownUp className="ic" />
                                    Gerar devolução
                                  </button>
                                )}
                                {podeImp && (
                                  <button className="it" onClick={() => (close(), imprimir([r.id]))}>
                                    <Printer className="ic" />
                                    Imprimir (A4)
                                  </button>
                                )}
                                {etapa === "venda" && podeImp && (
                                  <button className="it" onClick={() => (close(), imprimirDocumento(`/imprimir/cupom?id=${r.id}`, undefined, avisoPopupBloqueado(toast)))}>
                                    <Printer className="ic" />
                                    Imprimir cupom
                                  </button>
                                )}
                                {presente && podeImp && (
                                  <button className="it" onClick={() => (close(), imprimirDocumento(`/imprimir/cupom?id=${r.id}&presente=1`, undefined, avisoPopupBloqueado(toast)))} data-testid="cupom-presente">
                                    <Gift className="ic" />
                                    Cupom de presente
                                  </button>
                                )}
                                {podeEnviar && (
                                  <>
                                    <button className="it" onClick={() => (close(), enviar([r.id]))}>
                                      <Envelope className="ic" />
                                      Enviar por e-mail
                                    </button>
                                    <button className="it" onClick={() => (close(), whatsapp(r))}>
                                      <WhatsappLogo className="ic" />
                                      Enviar por WhatsApp
                                    </button>
                                  </>
                                )}
                                <button className="it" onClick={() => (close(), copiarLink(r))}>
                                  <LinkSimple className="ic" />
                                  {etapa === "venda" ? "Link de cobrança" : "Copiar link da proposta"}
                                </button>
                                {can(`${E.perm}.excluir`) && r.situacao.permite_edicao && !(etapa === "orcamento" && r.etapa === "venda") && (
                                  <>
                                    <div className="sep" />
                                    <button className="it" style={{ color: "var(--danger)" }} onClick={() => (close(), excluir([r.id]))}>
                                      <Trash className="ic" />
                                      Excluir
                                    </button>
                                  </>
                                )}
                              </>
                            )}
                          </Popover>
                        </div>
                      </td>
                    </tr>
                    );
                  })}
                </tbody>
              </table>
            </TabelaResponsiva>
            <CarregarMais lista={lista} />
            <RodapePaginacao total={lista.data?.total ?? 0} nome={E.nome} plural={E.plural.toLowerCase()} extra={<b className="num">{brl(lista.data?.soma)}</b>} botoes={false} />
          </>
        )}
      </CorpoDaLista>
      {node}
      <PreviaRapida etapa={etapa} alvo={previa} onClose={fecharPrevia} />
      <JanelasDoLote assinaturas={acoes.assinaturas} fecharAssinaturas={acoes.fecharAssinaturas} lote={acoes.lote} fecharLote={acoes.fecharLote} aoCriarLote={acoes.aoCriarLote} />
    </>
  );
}
