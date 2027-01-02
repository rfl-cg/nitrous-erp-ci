import { ArrowsClockwise, MagnifyingGlass, Receipt, ShoppingBag } from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { Link, useSearch } from "@tanstack/react-router";
import { lazy, useEffect } from "react";
import { useDebouncedValor } from "../../lib/debounce";
import { useEstadoDaTela, useReiniciarNaTela, VistaPorModo } from "../../lib/estado-da-tela";
import { brl } from "../../lib/format";
import { useCan } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { Button, Empty, Modal, Select, Spinner } from "../../ui/ui";
import { ErroApoio, ErroCarregar, erroDoDetalhe } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { CelulaAbrir } from "../../ui/LinkLinha";
import { CanaisPagina, MarcaCanal, nfeDoPedido, type Pedido, Selo, rotuloStatus, Paginas, useContas, useConfirmarEmissaoNfe } from "./comum";
import { DrawerPedido, useFaturarPedidos } from "./PedidoDrawer";
import { ComMicrofone } from "../../ui/Microfone";
import { FILTROS_PEDIDOS_CANAIS, pedidoElegivelNfe, useImportarPedidosCanais, useLoteNfeCanalQuery, usePedidosCanaisQuery, type FiltroPedidoCanal } from "./pedidos-regras";

const PedidosCanaisCelular = lazy(() => import("./celular/PedidosCanaisCelular").then((m) => ({ default: m.PedidosCanaisCelular })));

// CV-06: aba «Pedidos dos canais». Lista com filtros, gaveta com a linha do tempo e as pendências, e a NF-e em lote (emite e envia ao canal).

const FILTROS = FILTROS_PEDIDOS_CANAIS;
type Filtro = FiltroPedidoCanal;

function ResultadoLote({ id, pulados, onFechar }: { id: string | null; pulados: { pedido_id: string; motivo: string }[]; onFechar: () => void }) {
  const qc = useQueryClient();
  const lote = useLoteNfeCanalQuery(id);
  const l = lote.data;
  const andando = !l || l.status === "pendente" || l.status === "executando";
  useEffect(() => {
    if (l && !andando) qc.invalidateQueries({ queryKey: ["canais"] });
  }, [andando, l, qc]);
  const feitas = l ? l.contagem.autorizadas + l.contagem.rejeitadas + l.contagem.puladas + l.contagem.canceladas + l.contagem.geradas : 0;
  return (
    <Modal open={!!id} onClose={onFechar} title="NF-e dos pedidos dos canais" footer={<button className="btn primary" onClick={onFechar} data-testid="canais-lote-fechar">Fechar</button>}>
      <div data-testid="canais-lote" data-status={l?.status ?? "pendente"} className="cv-form">
        {erroDoDetalhe(lote) ? <ErroCarregar q={lote} oque="o andamento do lote" /> : !l ? <Spinner /> : (
          <>
            <p><b>{feitas} de {l.contagem.total}</b> pedidos processados{andando ? "…" : "."} {l.contagem.autorizadas > 0 && <>A NF-e autorizada é enviada automaticamente ao canal.</>}</p>
            <ul className="cv-lote">
              {l.itens.map((i) => (
                <li key={i.id} data-testid="canais-lote-item" data-status={i.status}>
                  <div><b>{i.numero_venda ? `Venda nº ${i.numero_venda}` : "Venda"}</b><small>{i.cliente_nome}</small></div>
                  <Selo tom={i.status === "autorizada" ? "ok" : i.status === "rejeitada" ? "cancel" : i.status === "pulada" ? "draft" : "wait"}>
                    {{ pendente: "Na fila", processando: "Enviando", autorizada: "Autorizada", gerada: "Rascunho", rejeitada: "Rejeitada", pulada: "Não emitida", cancelada: "Cancelada" }[i.status]}
                  </Selo>
                  {i.motivo && <small className="cv-neg">{i.motivo}</small>}
                </li>
              ))}
            </ul>
          </>
        )}
        {pulados.length > 0 && (
          <div className="cv-callout aviso" role="note">
            <div><b>{pulados.length} {pulados.length === 1 ? "pedido não incluído" : "pedidos não incluídos"}:</b>{pulados.map((p) => <p key={p.pedido_id}>{p.motivo}</p>)}</div>
          </div>
        )}
      </div>
    </Modal>
  );
}

export function PedidosCanais() {
  return <VistaPorModo celular={<PedidosCanaisCelular />} mesa={<PedidosCanaisMesa />} />;
}

function PedidosCanaisMesa() {
  const can = useCan();
  const modo = useModoUI();
  const busca = useSearch({ strict: false }) as { conta?: string; busca?: string };
  const contas = useContas(can("canais.ver"));
  const [filtro, setFiltro] = useEstadoDaTela<Filtro>("pedidos:filtro", "");
  const [texto, setTexto] = useEstadoDaTela("pedidos:busca", String(busca.busca ?? ""));
  const [conta, setConta] = useEstadoDaTela("pedidos:conta", busca.conta ?? "");
  const [pagina, setPagina] = useEstadoDaTela("pedidos:pagina", 1);
  const [sel, setSel] = useEstadoDaTela<string[]>("pedidos:selecao", []);
  const [aberto, setAberto] = useEstadoDaTela<string | null>("pedidos:aberto", null);
  const [lote, setLote] = useEstadoDaTela<{ id: string; pulados: { pedido_id: string; motivo: string }[] } | null>("pedidos:lote", null);
  const q = useDebouncedValor(texto.trim(), 300);
  const lista = usePedidosCanaisQuery(filtro, q, conta, pagina, can("canais.pedidos.ver"));
  useReiniciarNaTela("pedidos", [filtro, q, conta], () => { setPagina(1); setSel([]); });
  const itens = lista.data?.items ?? [];
  const total = lista.data?.total ?? 0;
  const faturar = useFaturarPedidos();
  const importar = useImportarPedidosCanais(contas.data ?? [], conta);
  const podeFaturar = can("canais.pedidos.faturar") && can("fiscal.notas.emitir");
  const elegiveis = itens.filter(pedidoElegivelNfe);
  const emissao = useConfirmarEmissaoNfe(itens);
  async function emitir() {
    if (!(await emissao.confirmar(sel))) return;
    try {
      const r = await faturar.mutateAsync(sel);
      setLote({ id: r.lote_id, pulados: r.pulados });
      setSel([]);
    } catch {
      // melhor-esforço: o aviso já saiu pelo toast
    }
  }
  const acoesLote = (
    <>
      {podeFaturar && <Button className="sm primary" carregando={faturar.isPending} onClick={emitir} data-testid="canais-emitir-lote"><Receipt className="ic" />Emitir NF-e e enviar ao canal</Button>}
    </>
  );
  const marcaTodos = elegiveis.length > 0 && elegiveis.every((p) => sel.includes(p.id));
  return (
    <CanaisPagina
      titulo="Pedidos dos canais"
      perm="canais.pedidos.ver"
      acoes={can("canais.sincronizar") ? <Button carregando={importar.isPending} onClick={() => importar.mutate()} data-testid="importar-pedidos"><ArrowsClockwise className="ic" />Buscar pedidos agora</Button> : undefined}
    >
      <ErroApoio consultas={[[contas, OQUE.contasCanais]]} />
      <div className="cv-barra">
        <div className="seg cv-seg" role="group" aria-label="Filtro dos pedidos">
          {FILTROS.map((f) => <button key={f.v} aria-pressed={filtro === f.v} onClick={() => setFiltro(f.v)} data-testid={`pedidos-filtro-${f.v || "todos"}`}>{f.t}</button>)}
        </div>
      </div>
      <div className="cv-barra">
        <label className="cv-busca"><MagnifyingGlass className="ic" aria-hidden /><ComMicrofone aoTexto={setTexto}><input value={texto} onChange={(e) => setTexto(e.target.value)} placeholder="Nº do pedido, do pacote ou comprador" aria-label="Buscar pedidos" data-testid="pedidos-busca" /></ComMicrofone></label>
        {(contas.data?.length ?? 0) > 1 && <Select value={conta} onChange={(e) => setConta(e.target.value)} placeholder="Todas as contas" options={(contas.data ?? []).map((c) => ({ value: c.id, label: c.apelido }))} aria-label="Conta" />}
      </div>
      {lista.isLoading ? <Spinner /> : lista.isError ? <Empty title="Não foi possível carregar os pedidos" text="Tente novamente em instantes." /> : itens.length === 0 ? (
        <Empty icon={<ShoppingBag />} title={filtro || q ? "Nenhum pedido com esse filtro" : "Nenhum pedido importado ainda"} text={filtro || q ? "Altere o filtro ou a busca." : "Os pedidos pagos dos canais conectados são recebidos aqui e convertidos em vendas do Nitrous."} />
      ) : (
        <>
          <TabelaResponsiva rotulo="Pedidos dos canais"
            className="table-wrap"
            reiniciar={`${filtro}${q}${conta}${pagina}`}
            lote={{ quantidade: sel.length, acoes: acoesLote, limpar: () => setSel([]) }}
            colunas={[
              { id: "sel", label: "Seleção", prioridade: 1, papel: "selecao" },
              { id: "pedido", label: "Pedido no canal", prioridade: 1 },
              { id: "venda", label: "Venda", prioridade: 2 },
              { id: "cliente", label: "Cliente", prioridade: 1 },
              { id: "itens", label: "Itens", prioridade: 3 },
              { id: "total", label: "Total", prioridade: 1 },
              { id: "status", label: "No canal", prioridade: 2 },
              { id: "nfe", label: "NF-e", prioridade: 1 },
            ]}
          >
            <table data-testid="pedidos-canais-lista">
              <thead>
                <tr>
                  <th style={{ width: 36 }}><input type="checkbox" aria-label="Selecionar todos os pedidos que podem ser faturados" checked={marcaTodos} disabled={elegiveis.length === 0 || !podeFaturar} onChange={(e) => setSel(e.target.checked ? elegiveis.map((p) => p.id) : [])} /></th>
                  <th>Pedido no canal</th><th>Venda</th><th>Cliente</th><th>Itens</th><th className="r">Total</th><th>No canal</th><th>NF-e</th>
                </tr>
              </thead>
              <tbody>
                {itens.map((p: Pedido) => {
                  const n = nfeDoPedido(p);
                  const pode = elegiveis.some((e) => e.id === p.id);
                  return (
                    <tr key={p.id} className="clicavel" {...linhaClicavel(() => setAberto(p.id))} data-testid="pedido-canal-linha" data-ext={p.ext_pedido_id}>
                      <td><input type="checkbox" aria-label={`Selecionar o pedido ${p.ext_pedido_id}`} disabled={!pode || !podeFaturar} checked={sel.includes(p.id)} onChange={(e) => setSel(e.target.checked ? [...sel, p.id] : sel.filter((x) => x !== p.id))} /></td>
                      <td><div className="cv-cel"><MarcaCanal canal={p.canal} pequena /><div><CelulaAbrir aoAbrir={() => setAberto(p.id)}><span className="mono">{p.ext_pedido_id}</span></CelulaAbrir><small>{p.conta_apelido}</small></div></div></td>
                      <td>{p.pedido_id && p.numero_venda !== null ? <Link to="/vendas/$id" params={{ id: p.pedido_id }} className="cv-lnk">nº {p.numero_venda}</Link> : <span className="muted">—</span>}</td>
                      <td>{p.cliente_nome || p.comprador}</td>
                      <td className="num">{p.itens.length} {p.itens.length === 1 ? "item" : "itens"}</td>
                      <td className="r num">{brl(p.bruto)}</td>
                      <td>{rotuloStatus(p.status_canal)}{p.situacao && <small className="cv-sub">→ {p.situacao}</small>}</td>
                      <td>{p.pendencia ? <Selo tom="wait">Pendência</Selo> : <Selo tom={n.tom}>{n.texto}</Selo>}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </TabelaResponsiva>
          <Paginas pagina={pagina} total={total} aoMudar={setPagina} />
        </>
      )}
      {sel.length > 0 && modo !== "celular" && (
        <div className="cv-bulk" role="toolbar" aria-label="Ações em lote" data-testid="canais-barra-lote">
          <span><b>{sel.length}</b> {sel.length === 1 ? "selecionado" : "selecionados"}</span>
          {acoesLote}
          <button className="btn ghost sm" onClick={() => setSel([])}>Limpar</button>
        </div>
      )}
      <DrawerPedido id={aberto} onFechar={() => setAberto(null)} />
      <ResultadoLote id={lote?.id ?? null} pulados={lote?.pulados ?? []} onFechar={() => setLote(null)} />
      {emissao.node}
    </CanaisPagina>
  );
}
