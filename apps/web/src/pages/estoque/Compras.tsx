import { RodapePaginacao } from "../../ui/Paginacao";
import { unitario } from "../itens/comum";
import { SeloAssinaturaXML } from "../../ui/SeloAssinaturaXML";
import { ArrowLeft, DownloadSimple, FileCode, PencilSimple, Plus, ShoppingCart, Trash, Wrench } from "@phosphor-icons/react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Link, useSearch } from "@tanstack/react-router";
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { brl, contagem } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { PedirAlteracao } from "../../ui/AprovacaoCaixa";
import { Drawer, Field, Num, Popover, Select, Spinner, ThAcoes, Input } from "../../ui/ui";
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
import { descontoTexto, ErroCondicoes } from "../financeiro/condicoes";
import { BuscaSelect } from "../itens/comum";
import { arquivoXMLLido } from "./compraXML";
import { CamposLote, loteVazio } from "./loteComum";
import { BuscaItem, CamposExtrasInputs, dataBRd, ComprasTabs, periodoDoMes, PeriodoPicker, SituacaoSelo, useSituacoes, VazioPeriodo, type Periodo } from "./comum";
import { linkSecao } from "../../lib/secao";
import { n2, parseNum, qtd } from "../../lib/numeros";
import { ativosOuAtual, buscarFornecedores, buscarTransportadoras, useCentros, useLojas } from "../../lib/listas-apoio";
import { OCULTO } from "../../ui/Protegido";
import { CampoEscolhido } from "../../ui/CampoEscolhido";
import { OQUE } from "../../lib/nomes-apoio";
import { useDebouncedValor } from "../../lib/debounce";
import { useAtalhoSalvar } from "../../lib/atalhos";
import { useSaidaSegura } from "../../lib/saida-segura";
import { radiosTeclado } from "../../ui/useAbasTeclado";
import { comUnidade, CelulaProduto, LinhaProduto } from "../../ui/LinhaProduto";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";
import {
  ConferenciaNotaFaixa,
  FORMAS_COMPRA,
  LANCAMENTO_TEXTO,
  sub,
  TIPOC,
  trocarUnidade,
  UnidadeDaCompra,
  useCompraForm,
  useComprasAcoes,
  type Linha,
  type RotaCompra,
} from "./comprasRegras";
import { useRecebimentoCelularAtivo } from "./recebimentoAtivo";

export type { Linha, RotaCompra } from "./comprasRegras";

const PessoaForm = lazy(() => import("../cadastros/PessoaForm").then((m) => ({ default: m.PessoaForm })));
// só baixa quando a pessoa abre a sugestão (mantém a tela de compras dentro do teto do chunk)
const SugestaoCompraModal = lazy(() => import("./SugestaoCompra").then((m) => ({ default: m.SugestaoCompraModal })));
const MarcasDaLinha = lazy(() => import("./MarcasDaLinha").then((m) => ({ default: m.MarcasDaLinha })));
const CompraGavetaMesa = lazy(() => import("./CompraGavetaMesa"));
const ComprasListaCelular = lazy(() => import("./celular/ComprasListaCelular"));
const CompraFormCelular = lazy(() => import("./celular/CompraFormCelular"));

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
  const modo = useModoUI();
  const recebimentoAtivo = useRecebimentoCelularAtivo();
  const celular = modo === "celular" || recebimentoAtivo;
  return celular ? (
    <Suspense fallback={<Spinner />}>
      <ComprasListaCelular key={`${rota}:${atrasadas}`} rota={rota} atrasadas={atrasadas} />
    </Suspense>
  ) : (
    <ComprasListaMesa rota={rota} atrasadas={atrasadas} />
  );
}

function ComprasListaMesa({ rota, atrasadas = false }: { rota: RotaCompra; atrasadas?: boolean }) {
  const cfg = TIPOC[rota];
  const can = useCan();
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
  const [sugerindo, setSugerindo] = useState<boolean>(); // sem valor: nunca aberta, nem baixada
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
  const itens = lista.data?.items ?? [];
  const soma = itens.reduce((s, c) => s + parseNum(c.total), 0);
  const algumOculto = itens.some((c) => c.valores_ocultos || !c.total); // YT-10 (conferência cega) e custo-58 (custo oculto) escondem o total

  const { excluir, trocarSituacao, lerXML, node, gerenteNode } = useComprasAcoes(rota, () => {
    setSel([]);
    setAberto(null);
  });

  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Compras</div>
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
                    <button className="it" style={{ color: "var(--danger)" }} onClick={() => (close(), void excluir(sel))}>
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
              <input ref={xml} type="file" accept=".xml,text/xml" hidden onChange={(e) => e.target.files?.[0] && void lerXML(e.target.files[0])} data-testid="arquivo-xml" />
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
      <ComprasTabs />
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
        <CampoBusca
          valor={q} aoMudar={setQ} rotulo="Buscar compra" placeholder="Fornecedor, número ou nº da NF-e"
          sugestoes={{
            buscar: async (t, signal) => (await api.call(api.client.GET(`/${rota}` as "/compras-produtos", { params: { query: { ...filtros, q: t, per_page: MAX_SUGESTOES } }, signal }))).items ?? [],
            linha: (c) => ({
              titulo: `Compra nº ${c.numero} · ${c.fornecedor_fantasia || c.fornecedor_nome}`,
              detalhe: [dataBRd(c.data_emissao), c.situacao.nome, c.nfe_numero && `NF-e ${c.nfe_numero}`].filter(Boolean).join(" · "),
              colunas: [!c.valores_ocultos && { titulo: "Total", valor: brl(c.total) }],
            }),
            abrir: (c) => setAberto(c.id),
          }}
        />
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
          <TabelaResponsiva rotulo={cfg.titulo} className="table-wrap reveal" colunas={COLUNAS_COMPRAS} reiniciar={JSON.stringify([periodo, itens.map((i) => i.id)])} lote={{ quantidade: sel.length, limpar: () => setSel([]), acoes: can("estoque.compras.excluir") ? <button className="btn" onClick={() => void excluir(sel)}>Excluir selecionadas</button> : null }}><table>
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
        {aberto && (
          <Suspense fallback={<Spinner />}>
            <CompraGavetaMesa rota={rota} id={aberto} onClose={() => setAberto(null)} trocarSituacao={trocarSituacao} excluir={excluir} />
          </Suspense>
        )}
      </Drawer>
      {sugerindo !== undefined && (
        <Suspense fallback={null}>
          <SugestaoCompraModal open={sugerindo} onClose={() => setSugerindo(false)} />
        </Suspense>
      )}
      {node}
      {gerenteNode}
      {exportacao.node}
    </>
  );
}

// ---------------- Formulário ----------------

export function CompraForm({ rota, id }: { rota: RotaCompra; id?: string }) {
  return useModoUI() === "celular" ? (
    <Suspense fallback={<Spinner />}>
      <CompraFormCelular key={id ?? rota} rota={rota} id={id} />
    </Suspense>
  ) : (
    <CompraFormMesa rota={rota} id={id} />
  );
}

function CompraFormMesa({ rota, id }: { rota: RotaCompra; id?: string }) {
  const liberar = useRef<() => void>(() => {});
  const f = useCompraForm({ rota, id, aoLiberarSaida: () => liberar.current() });
  const saida = useSaidaSegura(f.tocou);
  liberar.current = saida.liberar;
  useAtalhoSalvar(f.salvar);

  if (id && erroDoDetalhe(f.existente)) return <ErroCarregar q={f.existente} oque="a compra" />;
  if (id && !f.versao) return <Spinner />;
  if (f.cadastrandoForn)
    return (
      <Suspense fallback={<Spinner />}>
        {saida.node}
        <PessoaForm
          rota="fornecedores"
          embutido={{
            aoSalvar: (p) => {
              f.alterar(f.setForn)({ id: p.id, nome: p.nome });
              f.setCadastrandoForn(false);
            },
            aoFechar: () => f.setCadastrandoForn(false),
          }}
        />
      </Suspense>
    );

  const semValor = f.custoOculto ? { disabled: true, placeholder: "—", title: OCULTO } : {};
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
            <tr key={`${l.item_id}-${f.idsLinhas.chave(i)}`}>
              <td className="nome" data-label="Item">
                <CelulaProduto foto={l.foto_id}>
                  <b>{l.nome}</b>
                  <small>
                    {l.codigo}
                    {f.temMenu(l, tipo) && (
                      <Suspense fallback={null}>
                        <MarcasDaLinha linha={l} aoTrocar={(nova) => f.alterar(f.setLinhas)((ls) => ls.map((x, j) => (j === i && x.item_id === l.item_id ? nova : x)))} />
                      </Suspense>
                    )}
                  </small>
                </CelulaProduto>
                {l.uso_consumo && <small data-testid="linha-uso-consumo" style={{ display: "block" }}>Uso e consumo · sem estoque, só financeiro</small>}
                {l.ativo_imobilizado && <small data-testid="linha-ativo" style={{ display: "block" }}>Ativo imobilizado · sem estoque, só financeiro</small>}
                {l.controla_lote && (
                  <div className="lote-cel">
                    <CamposLote
                      nome={l.nome}
                      valor={l.lote ?? loteVazio()}
                      onChange={(v) => f.alterar(f.setLinhas)((ls) => ls.map((x, j) => (j === i ? { ...x, lote: v } : x)))}
                      obrigatorioValidade={l.validade_obrigatoria !== false}
                      erros={{ lote: f.erros[`itens.${i}.lote`], validade: f.erros[`itens.${i}.validade`], fabricacao: f.erros[`itens.${i}.fabricacao`] }}
                    />
                  </div>
                )}
                {tipo === "produto" && (
                  <UnidadeDaCompra
                    l={l}
                    aoEscolher={(e) => f.alterar(f.setLinhas)((ls) => ls.map((x, j) => (j === i ? trocarUnidade(x, e) : x)))}
                    aoMarcar={(v, fatorCad) => f.alterar(f.setLinhas)((ls) => ls.map((x, j) => (j === i ? { ...x, embalagem: v, fatorCad } : x)))}
                    erro={f.erros[`itens.${i}.embalagem_id`] ?? f.erros[`itens.${i}.em_embalagem`]}
                  />
                )}
              </td>
              <td data-label="Detalhes">
                <input className="cell txt" value={l.detalhes} onChange={(e) => f.setCampoLinha(i, "detalhes", e.target.value)} placeholder="—" aria-label={`Detalhes de ${l.nome}`} />
              </td>
              <td className="r" data-label="Quantidade">
                <input className={`cell num ${f.erros[`itens.${i}.quantidade`] ? "invalid" : ""}`} inputMode={f.gerais?.casas_quantidades === 0 ? "numeric" : "decimal"} value={l.quantidade} onChange={(e) => f.setCampoLinha(i, "quantidade", e.target.value)} aria-label={`Quantidade de ${l.nome}`} />
                {f.erros[`itens.${i}.quantidade`] && <small className="err">{f.erros[`itens.${i}.quantidade`]}</small>}
              </td>
              {tipo === "produto" && <td className="muted" data-label="Un.">{l.unidade}</td>}
              <td className="r" data-label="Valor de custo">
                <input className="cell num" inputMode="decimal" value={l.custo_unit} {...semValor} onChange={(e) => f.setCampoLinha(i, "custo_unit", e.target.value)} onBlur={(e) => e.target.value && f.setCampoLinha(i, "custo_unit", unitario(e.target.value, f.casasValores))} aria-label={`Valor de custo de ${l.nome}`} />
              </td>
              <td className="r" data-label="Desconto">
                <input className="cell num" inputMode="decimal" value={l.desconto} onChange={(e) => f.setCampoLinha(i, "desconto", e.target.value)} placeholder="R$" aria-label={`Desconto de ${l.nome}`} {...semValor} />
              </td>
              <td className="r num" data-label="Subtotal">{f.custoOculto ? "—" : brl(sub(l))}</td>
              <td>
                <button className="icon-btn rm" onClick={() => f.alterar(f.setLinhas)(f.idsLinhas.remover(f.linhas, i))} aria-label={`Remover ${l.nome}`}>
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
        {f.custoOculto && (
          <p className="muted" role="note" data-testid="custo-oculto">
            Os valores de compra estão ocultos para você. Ao salvar, os valores registrados são mantidos; item novo é incluído com o custo do cadastro ou da nota importada.
          </p>
        )}
        {f.config.data?.custo_compra === "nao_atualizar" && f.cfg.tipo === "produto" && (
          <p className="muted" role="note">
            O custo dos produtos não é atualizado por esta compra: a configuração «Valor de custo nas compras» está em «Não atualizar» (Compras › Configurações de compras).
          </p>
        )}
      </header>
      {f.prod.length > 0 ? tabela(f.prod, "produto") : <div className="empty" style={{ padding: 14 }}>Nenhum produto nesta compra</div>}
      <div className="addrow">
        <BuscaItem tipo="produto" uso="compra" onPick={f.adicionar} />
        {f.cfg.tipo === "produto" && (
          <button className="btn ghost" onClick={() => void f.carregarDoFornecedor()} type="button">
            Carregar itens do fornecedor
          </button>
        )}
      </div>
      {f.semVinculo.length > 0 && (
        <div className="note warn" style={{ marginTop: 12, display: "block" }}>
          <b>{contagem(f.semVinculo.length, "item", "itens")} da nota sem produto no cadastro.</b> Busque o produto correspondente, cadastre como produto novo, ignore (uso e consumo) ou marque como ativo imobilizado (os dois: só financeiro):
          {f.semVinculo.map((x, k) => (
            <div key={k} style={{ display: "flex", flexWrap: "wrap", gap: 10, alignItems: "center", marginTop: 8, color: "var(--text)" }}>
              <LinhaProduto como="div" style={{ flex: "1 1 260px", padding: 0 }} nome={x.nome} colunas={[{ titulo: "Quantidade", valor: comUnidade(qtd(x.quantidade), x.unidade) }, { titulo: "Preço", valor: brl(x.custo_unit) }]} />
              <div style={{ display: "flex", flexWrap: "wrap", gap: 8 }}>
                {f.can("itens.produtos.criar") && (
                  <button type="button" className="btn" disabled={f.resolvendo !== null} aria-busy={f.resolvendo === k} onClick={() => void f.cadastrarDaNota(x, k)} data-testid="item-nfe-cadastrar">
                    {f.resolvendo === k ? "Cadastrando…" : "Cadastrar como produto novo"}
                  </button>
                )}
                <button type="button" className="btn ghost" disabled={f.resolvendo !== null} onClick={() => void f.ignorarDaNota(x, k)} data-testid="item-nfe-ignorar" title="O item não entra no estoque nem é cadastrado como produto: apenas o valor é lançado no contas a pagar">
                  Ignorar (uso e consumo)
                </button>
                <button type="button" className="btn ghost" disabled={f.resolvendo !== null} onClick={() => void f.ignorarDaNota(x, k, true)} data-testid="item-nfe-ativo" title="Bem de uso da empresa (máquina, móvel, equipamento): não entra no estoque; apenas o valor é lançado no contas a pagar">
                  Ativo imobilizado
                </button>
              </div>
              <div style={{ width: 260, maxWidth: "100%", minWidth: 0 }} className="addrow">
                <BuscaItem
                  tipo="produto"
                  uso="compra"
                  placeholder="Vincular a…"
                  onPick={(s) => f.vincularDaNota(x, k, s)}
                />
              </div>
            </div>
          ))}
        </div>
      )}
      {f.erros.itens && <small className="err">{f.erros.itens}</small>}
    </section>
  );
  const secServ = (
    <section className="fsec reveal" id="c-serv" key="s">
      <header>
        <h2>Serviços</h2>
        <p>Busque o serviço e informe a quantidade e o valor de custo.</p>
      </header>
      {f.serv.length > 0 ? tabela(f.serv, "servico") : <div className="empty" style={{ padding: 14 }}>Nenhum serviço nesta compra</div>}
      <div className="addrow">
        <BuscaItem tipo="servico" uso="compra" placeholder="Buscar serviço" onPick={f.adicionar} />
      </div>
    </section>
  );
  const secoes: [string, string, number?][] = [
    ["c-dados", "Dados"],
    ...((f.cfg.tipo === "produto"
      ? [
          ["c-prod", "Produtos", f.prod.length],
          ["c-serv", "Serviços", f.serv.length],
        ]
      : [
          ["c-serv", "Serviços", f.serv.length],
          ["c-prod", "Produtos", f.prod.length],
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
      {f.gerenteNode}
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to={`/estoque/${rota}`} className="back">
              <ArrowLeft className="ic sm" /> {f.cfg.titulo}
            </Link>
          </div>
          <h1>{id ? `Editar compra nº ${f.numero}` : `Nova ${f.cfg.nome}`}</h1>
          <div className="sub">{f.existente.data?.loja_nome ?? f.me.data?.loja_atual?.nome}</div>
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
          <ErroApoio consultas={[[f.situacoes, OQUE.situacoes], [f.centros, OQUE.centros], [f.configGerais, OQUE.casas]]} />
          {id && f.recusa && <PedirAlteracao tipo="compra" alvoId={id} recusa={f.recusa} />}
          <section className="fsec reveal" id="c-dados">
            <header>
              <h2>Dados da compra</h2>
              <p>Número, fornecedor, data de emissão, situação e classificação.</p>
            </header>
            <SeloAssinaturaXML verificacao={f.xmlImportado?.nfe_chave === f.chave ? f.xmlImportado.verificacao_xml : f.existente.data?.nfe_chave === f.chave ? f.existente.data.verificacao_xml : undefined} motivo />
            {f.conferencia && <ConferenciaNotaFaixa c={f.conferencia} onTrocar={arquivoXMLLido() && !id ? f.trocarPedidoConferencia : undefined} />}
            {id && f.existente.data?.conferencia && <ConferenciaNotaFaixa c={f.existente.data.conferencia} />}
            {f.fornXML && (
              <div className="note warn">
                <div style={{ flex: 1 }}>
                  <b>Fornecedor da nota não cadastrado:</b> {f.fornXML.nome} ({f.fornXML.documento})
                </div>
                <button className="btn" onClick={() => void f.cadastrarFornXML()}>
                  Cadastrar fornecedor
                </button>
              </div>
            )}
            {f.forn && <ErroOpcoes q={f.fornCompra} oque="a situação do fornecedor para compras" />}
            {f.forn && f.compraSit !== "liberado" && (
              <div className="note warn" role="alert" data-testid="aviso-fornecedor-compra">
                <div style={{ flex: 1 }}>
                  <b>Fornecedor {f.compraSit === "bloqueado" ? "bloqueado" : "em espera"} para compras:</b> {f.fornCompra.data?.compra_motivo || "sem motivo informado"}
                  {f.fornCompra.data?.compra_libera_em ? ` (até ${dataBRd(f.fornCompra.data.compra_libera_em)})` : ""}.{" "}
                  {f.compraSit === "bloqueado" ? "A compra não será salva: libere o fornecedor no cadastro." : "É possível salvar após a confirmação."}
                  {f.compraSit === "em_espera" && (
                    <label style={{ display: "flex", alignItems: "center", gap: 8, marginTop: 8, minHeight: 44 }}>
                      <input type="checkbox" checked={f.confirmaEspera} onChange={(e) => f.setConfirmaEspera(e.target.checked)} data-testid="confirmar-espera" />
                      Comprar mesmo assim
                    </label>
                  )}
                </div>
              </div>
            )}
            <div className="fgrid g4">
              <Field como="div" label="Número" error={f.erros.numero} hint={f.editNum || id ? undefined : "Automático"}>
                <div className="inbtn">
                  <Input className="num" value={f.editNum || id ? f.numero : f.previaNum} disabled={!f.editNum} onChange={(e) => f.alterar(f.setNumero)(e.target.value)} aria-label="Número" />
                  <button className="btn" type="button" aria-label="Editar número" onClick={() => (f.setEditNum(true), !f.numero && f.previaNum && f.alterar(f.setNumero)(f.previaNum))}>
                    <PencilSimple className="ic" />
                  </button>
                </div>
              </Field>
              <Field como="div" label="Fornecedor" req span={2} error={f.erros.fornecedor_id}>
                {f.forn ? (
                  <CampoEscolhido nome={f.forn.nome} campo="Fornecedor" rotulo="Alterar fornecedor" onLimpar={() => f.alterar(f.setForn)(null)} />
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
                    onPick={f.escolherFornecedor}
                  />
                )}
                {!f.forn && f.cfg.tipo === "servico" && f.can("cadastros.fornecedores.criar") && (
                  <button type="button" className="btn ghost" style={{ marginTop: 6 }} onClick={() => f.setCadastrandoForn(true)} data-testid="novo-fornecedor">
                    <Plus className="ic" />
                    Novo fornecedor
                  </button>
                )}
              </Field>
              <Field label="Data de emissão" req error={f.erros.data_emissao}>
                <Input type="date" value={f.emissao} onChange={(e) => f.alterar(f.setEmissao)(e.target.value)} aria-label="Data de emissão" />
              </Field>
              <Field label="Situação" req error={f.erros.situacao_id}>
                <Select value={f.situacao} onChange={(e) => f.alterar(f.setSituacao)(e.target.value)} options={(f.situacoes.data ?? []).map((s) => ({ value: s.id, label: s.nome }))} aria-label="Situação" />
                {f.sitAtual && (
                  <small className="lanca" data-testid="lanca">
                    Ao salvar: <b>{LANCAMENTO_TEXTO[f.sitAtual.lancamento] ?? f.sitAtual.lancamento}</b>
                  </small>
                )}
              </Field>
              <Field label="Número da NF-e" error={f.erros.nfe_numero}>
                <Input value={f.nfe} onChange={(e) => f.alterar(f.setNfe)(e.target.value)} placeholder="Opcional" aria-label="Número da NF-e" />
              </Field>
              <Field label="Centro de custo" span={2}>
                <Select value={f.cc} onChange={(e) => f.alterar(f.setCc)(e.target.value)} placeholder="Nenhum" options={ativosOuAtual(f.centros.data, f.cc).map((c) => ({ value: c.id, label: c.nome }))} aria-label="Centro de custo" />
              </Field>
            </div>
            <CamposExtrasInputs entidade="compra" valores={f.extras} onChange={f.alterar(f.setExtras)} erros={f.erros} />
          </section>

          {f.cfg.tipo === "produto" ? [secProd, secServ] : [secServ, secProd]}

          <section className="fsec reveal" id="c-transp">
            <header>
              <h2>Transporte</h2>
              <p>Valor do frete e a transportadora que fez a entrega.</p>
            </header>
            <div className="fgrid g4">
              <Field como="div" label="Transportadora" span={2}>
                {f.transp ? (
                  <CampoEscolhido nome={f.transp.nome} campo="Transportadora" rotulo="Alterar transportadora" onLimpar={() => f.alterar(f.setTransp)(null)} />
                ) : (
                  <BuscaSelect
                    label="Transportadora"
                    placeholder="Digite para buscar"
                    buscar={buscarTransportadoras}
                    render={(p) => p.nome}
                    onPick={(p) => f.alterar(f.setTransp)({ id: p.id, nome: p.nome })}
                  />
                )}
              </Field>
              {money("Valor do frete", f.frete, f.alterar(f.setFrete), f.erros.frete)}
              <Field como="div" label=" ">
                <label className="ck" style={{ height: 34 }}>
                  <input type="checkbox" checked={f.freteSoma} disabled={f.custoOculto} onChange={(e) => f.alterar(f.setFreteSoma)(e.target.checked)} /> Somar ao total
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
              {money("Impostos", f.impostos, f.alterar(f.setImpostos), f.erros.impostos)}
              <Field como="div" label=" ">
                <label className="ck" style={{ height: 34 }}>
                  <input type="checkbox" checked={f.impSoma} disabled={f.custoOculto} onChange={(e) => f.alterar(f.setImpSoma)(e.target.checked)} /> Somar ao total
                </label>
              </Field>
              <Field como="div" label="Desconto" error={f.erros.desconto}>
                <div style={{ display: "flex", alignItems: "center" }}>
                  <Input className="num" inputMode="decimal" value={f.desc} onChange={(e) => f.alterar(f.setDesc)(e.target.value)} aria-label="Desconto" style={{ flex: 1 }} {...semValor} />
                  <span className="seg-r">
                    <button type="button" aria-pressed={f.descTipo === "valor"} disabled={f.custoOculto} onClick={() => f.alterar(f.setDescTipo)("valor")}>
                      R$
                    </button>
                    <button type="button" aria-pressed={f.descTipo === "percentual"} disabled={f.custoOculto} onClick={() => f.alterar(f.setDescTipo)("percentual")}>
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
            {((f.condicoes.data?.length ?? 0) > 0 || opcoesFalharam(f.condicoes)) && (
              <div className="fgrid g4" style={{ marginBottom: 12 }}>
                <Field label="Condição de pagamento" span={2} error={f.condErro || f.erros.condicao_pagamento_id} hint={f.condicaoId ? `${f.condOrigem ? `${f.condOrigem}. ` : ""}As parcelas seguem a condição e podem ser editadas individualmente.` : "Sem condição, as parcelas são iguais por intervalo."}>
                  {f.condicoes.data && (
                    <Select
                      value={f.condicaoId}
                      onChange={(e) => {
                        f.condManual.current = true;
                        f.alterado.current = true;
                        f.setTocou(true);
                        void f.aplicarCondicao(e.target.value);
                      }}
                      placeholder="Sem condição (parcelas iguais)"
                      options={(f.condicoes.data ?? []).filter((c) => c.ativa || c.id === f.condicaoId).map((c) => ({ value: c.id, label: c.nome }))}
                      aria-label="Condição de pagamento"
                      data-testid="condicao-pagamento"
                    />
                  )}
                  <ErroCondicoes />
                </Field>
              </div>
            )}
            <div className="type-pick" style={{ gridTemplateColumns: "repeat(2, minmax(0, 1fr))", maxWidth: 560 }} role="radiogroup" aria-label="Forma de pagamento" {...radiosTeclado()}>
              <button type="button" role="radio" aria-checked={f.pag === "avista"} onClick={() => f.alterar(f.setPag)("avista")}>
                <DownloadSimple className="ic" />
                <b>À vista</b>
                <small>Uma conta a pagar no vencimento</small>
              </button>
              <button type="button" role="radio" aria-checked={f.pag === "parcelado"} onClick={() => f.alterar(f.setPag)("parcelado")}>
                <ShoppingCart className="ic" />
                <b>Parcelado</b>
                <small>Divide o total em várias contas</small>
              </button>
            </div>
            <div className="fgrid g4">
              {f.pag === "parcelado" && (
                <Field label="Parcelas">
                  <input className="num" value={f.nParc} onChange={(e) => (f.alterar(f.setNParc)(e.target.value), f.alterar(f.setParcelas)(null), f.alterar(f.setCondicaoId)(""))} aria-label="Parcelas" />
                </Field>
              )}
              <Field label={f.pag === "parcelado" ? "1º vencimento" : "Vencimento"}>
                <input type="date" value={f.venc} onChange={(e) => (f.alterar(f.setVenc)(e.target.value), f.alterar(f.setParcelas)(null), f.alterar(f.setCondicaoId)(""), f.setDescAvista(null))} aria-label="Vencimento" />
              </Field>
              {f.pag === "parcelado" && (
                <Field label="Intervalo (dias)">
                  <input className="num" value={f.intervalo} onChange={(e) => (f.alterar(f.setIntervalo)(e.target.value), f.alterar(f.setParcelas)(null), f.alterar(f.setCondicaoId)(""))} aria-label="Intervalo" />
                </Field>
              )}
              <Field label="Forma">
                <Select
                  value={f.forma}
                  onChange={(e) => (f.alterar(f.setForma)(e.target.value), f.alterar(f.setParcelas)(f.condicaoId && f.parcelas ? f.parcelas.map((x) => ({ ...x, forma: e.target.value })) : null))}
                  options={[...FORMAS_COMPRA]}
                  aria-label="Forma"
                />
              </Field>
            </div>
            {f.pag === "parcelado" && (
              <div className="table-wrap" style={{ marginTop: 12 }}>
                <table aria-label="Parcelas do pagamento" className="itab linhas-cartoes">
                  <thead>
                    <tr>
                      <th>Parcela</th>
                      <th>Vencimento</th>
                      <th className="r">Valor</th>
                      {f.temDesc && <th>Desconto por antecipação</th>}
                    </tr>
                  </thead>
                  <tbody>
                    {f.parcelasFinal.map((p, k) => (
                      <tr key={k}>
                        <td data-label="Parcela">
                          {k + 1}/{f.parcelasFinal.length}
                        </td>
                        <td data-label="Vencimento">
                          <input type="date" className="cell" style={{ width: 150, textAlign: "left" }} value={p.vencimento} onChange={(e) => ((f.editouParc.current = true), f.alterar(f.setParcelas)(f.parcelasFinal.map((x, j) => (j === k ? { ...x, vencimento: e.target.value, ...(x.desconto_ate && x.desconto_ate > e.target.value ? { desconto_ate: e.target.value } : {}) } : x))))} aria-label={`Vencimento da parcela ${k + 1}`} />
                        </td>
                        <td className="r" data-label="Valor">
                          <input className="cell num" value={p.valor} onChange={(e) => ((f.editouParc.current = true), f.alterar(f.setParcelas)(f.parcelasFinal.map((x, j) => (j === k ? { ...x, valor: e.target.value } : x))))} aria-label={`Valor da parcela ${k + 1}`} {...semValor} />
                        </td>
                        {f.temDesc && (
                          <td data-label="Desconto por antecipação" className="muted">
                            {descontoTexto(p.desconto_pct, p.desconto_ate)}
                          </td>
                        )}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
            {(f.erros.parcelas || (!f.custoOculto && Math.abs(f.somaParc - f.total) > 0.009)) && (
              <small className="err" style={{ display: "block", marginTop: 8 }}>
                {f.erros.parcelas ?? `A soma das parcelas (${brl(f.somaParc)}) é diferente do total (${brl(f.total)}).`}{" "}
                <button className="btn ghost" style={{ height: 24 }} onClick={() => {
                  f.alterado.current = true;
                  f.setTocou(true);
                  if (f.condicaoId) void f.aplicarCondicao(f.condicaoId, f.condOrigem);
                  else f.setParcelas(null);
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
                <textarea rows={3} value={f.obs} onChange={(e) => f.alterar(f.setObs)(e.target.value)} placeholder="Sai impressa na compra" />
              </Field>
              <Field label="Observações internas">
                <textarea rows={3} value={f.obsInt} onChange={(e) => f.alterar(f.setObsInt)(e.target.value)} placeholder="Uso interno, não sai na impressão" />
              </Field>
            </div>
          </section>
        </div>
      </div>
      <div className="savebar">
        <span className="muted">
          {Object.keys(f.erros).length ? (
            <span style={{ color: "var(--danger)" }}>Confira os campos destacados</span>
          ) : (
            <>
              {f.linhas.length} itens{!f.custoOculto && ` · itens ${brl(f.totalItens)}`}
            </>
          )}
        </span>
        <div className="actions">
          <span className="muted" style={{ alignSelf: "center", fontSize: 12 }}>
            Valor total
          </span>
          <b className="num" style={{ fontSize: 20, alignSelf: "center", marginRight: 8 }} data-testid="total-compra" title={f.custoOculto ? OCULTO : undefined}>
            {f.custoOculto ? "—" : brl(f.total)}
          </b>
          <Link to={`/estoque/${rota}`} className="btn ghost">
            Cancelar
          </Link>
          <button className="btn primary" onClick={() => void f.salvar()} disabled={f.salvando || f.linhas.length === 0} data-testid="salvar-compra">
            {f.salvando ? "Salvando…" : "Salvar compra"} <span className="kbd">Ctrl S</span>
          </button>
        </div>
      </div>
    </section>
  );
}
