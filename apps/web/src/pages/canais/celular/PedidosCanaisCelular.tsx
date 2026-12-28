// Pedidos dos canais no celular (CEL-08, desenho `canais.webp`):
// busca com microfone, filtros em pílulas + folha de conta, lista por data com seleção direta para NF-e em lote,
// detalhe do pedido em folha com LinhaProduto, linha do tempo, pendências e valores do canal.
import { ArrowRight, ArrowsClockwise, CheckCircle, Circle, Funnel, Link as LinkIcon, MagnifyingGlass, Receipt, ShoppingBag, Warning, X } from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { Link, useSearch } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import { diaISO } from "../../../lib/datas";
import { useDebouncedValor } from "../../../lib/debounce";
import { brl, diaHoraBR, plural } from "../../../lib/format";
import { useFormatosGerais } from "../../../lib/gerais";
import { OQUE } from "../../../lib/nomes-apoio";
import { useCan } from "../../../lib/session";
import { useReiniciarAoTrocar } from "../../../lib/useReiniciarAoTrocar";
import { Folha, FolhaDeFiltros } from "../../../ui/celular/Folha";
import { ListaCelular, porData } from "../../../ui/celular/ListaCelular";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { TopoSelecao } from "../../../ui/celular/Topo";
import { ErroApoio, ErroCarregar, erroDoDetalhe } from "../../../ui/ErroCarregar";
import { juntar, LinhaProduto } from "../../../ui/LinhaProduto";
import { ComMicrofone } from "../../../ui/Microfone";
import { Button, Empty, Field, Select, Spinner } from "../../../ui/ui";
import { ehLojaPropria, MarcaCanal, nfeDoPedido, NOME_CANAL, Paginas, POR_PAGINA, rotuloStatus, Selo, useContas, type Pedido } from "../comum";
import { useFaturarPedidos } from "../PedidoDrawer";
import {
  FILTROS_PEDIDOS_CANAIS,
  pedidoElegivelNfe,
  PENDENCIA_ACAO,
  useAcoesPedidoCanal,
  useDetalhePedidoCanalQuery,
  useImportarPedidosCanais,
  useLoteNfeCanalQuery,
  usePedidosCanaisQuery,
  type FiltroPedidoCanal,
} from "../pedidos-regras";
import "../../vendas/celular/pos-venda-celular.css";

function ResultadoLoteFolha({ id, pulados, onFechar }: { id: string | null; pulados: { pedido_id: string; motivo: string }[]; onFechar: () => void }) {
  const qc = useQueryClient();
  const lote = useLoteNfeCanalQuery(id);
  const l = lote.data;
  const andando = !l || l.status === "pendente" || l.status === "executando";
  useEffect(() => {
    if (l && !andando) qc.invalidateQueries({ queryKey: ["canais"] });
  }, [andando, l, qc]);
  const feitas = l ? l.contagem.autorizadas + l.contagem.rejeitadas + l.contagem.puladas + l.contagem.canceladas + l.contagem.geradas : 0;

  return (
    <Folha
      aberta={Boolean(id)}
      onFechar={onFechar}
      titulo="NF-e dos pedidos dos canais"
      rodape={
        <Button type="button" className="cel-bt primary alto largo" onClick={onFechar} data-testid="canais-lote-fechar">
          Fechar
        </Button>
      }
    >
      <div className="c8-pilha" data-testid="canais-lote" data-status={l?.status ?? "pendente"}>
        {erroDoDetalhe(lote) ? (
          <ErroCarregar q={lote} oque="o andamento do lote" />
        ) : !l ? (
          <Spinner />
        ) : (
          <>
            <p className="c8-mudo">
              <b>{feitas} de {l.contagem.total}</b> pedidos processados{andando ? "…" : "."} {l.contagem.autorizadas > 0 && <>A NF-e autorizada é enviada automaticamente ao canal.</>}
            </p>
            <ul className="cel-cartao cel-lista">
              {l.itens.map((i) => (
                <li key={i.id} className="c8-item-cartao" data-testid="canais-lote-item" data-status={i.status}>
                  <div className="c8-item-topo">
                    <div className="c8-item-info">
                      <strong>{i.numero_venda ? `Venda nº ${i.numero_venda}` : "Venda"}</strong>
                      <small>{i.cliente_nome}</small>
                      {i.motivo && <small className="cv-neg">{i.motivo}</small>}
                    </div>
                    <Selo tom={i.status === "autorizada" ? "ok" : i.status === "rejeitada" ? "cancel" : i.status === "pulada" ? "draft" : "wait"}>
                      {{ pendente: "Na fila", processando: "Enviando", autorizada: "Autorizada", gerada: "Rascunho", rejeitada: "Rejeitada", pulada: "Não emitida", cancelada: "Cancelada" }[i.status]}
                    </Selo>
                  </div>
                </li>
              ))}
            </ul>
          </>
        )}
        {pulados.length > 0 && (
          <div className="c8-aviso alerta" role="note">
            <b>{pulados.length} {pulados.length === 1 ? "pedido não incluído" : "pedidos não incluídos"}:</b>
            {pulados.map((p) => <p key={p.pedido_id}>{p.motivo}</p>)}
          </div>
        )}
      </div>
    </Folha>
  );
}

function DetalhePedidoFolha({ id, onFechar }: { id: string | null; onFechar: () => void }) {
  const fmt = useFormatosGerais();
  const can = useCan();
  const q = useDetalhePedidoCanalQuery(id);
  const p = q.data;
  const faturar = useFaturarPedidos();
  const { tentar, reenviar } = useAcoesPedidoCanal();
  const semVinculo = p?.itens.find((i) => !i.item_id);
  const nfe = p ? nfeDoPedido(p) : null;
  const temNota = Boolean(p?.nota_id);

  return (
    <Folha
      aberta={Boolean(id)}
      onFechar={onFechar}
      titulo={p ? `Pedido ${p.ext_pedido_id}` : "Pedido do canal"}
      rodape={
        p ? (
          <>
            <Button type="button" className="cel-bt alto" onClick={onFechar}>Fechar</Button>
            {can("canais.pedidos.faturar") && p.pedido_id && (p.nfe === "sem_nota" || (p.nfe === "erro" && !temNota)) && !p.pendencia && p.status_canal !== "cancelado" && (
              <Button type="button" className="cel-bt primary alto" carregando={faturar.isPending} onClick={() => faturar.mutate([p.id])} data-testid="pedido-emitir-nfe">
                <Receipt aria-hidden="true" />
                {ehLojaPropria(p.canal) ? "Emitir NF-e" : "Emitir NF-e e enviar ao canal"}
              </Button>
            )}
            {can("canais.pedidos.faturar") && !ehLojaPropria(p.canal) && (p.nfe === "autorizada" || (p.nfe === "erro" && temNota)) && (
              <Button type="button" className="cel-bt primary alto" carregando={reenviar.isPending} onClick={() => reenviar.mutate(p)} data-testid="pedido-enviar-nfe">
                Enviar NF-e ao canal
                <ArrowRight aria-hidden="true" />
              </Button>
            )}
          </>
        ) : undefined
      }
    >
      <div className="c8-pilha" data-testid="pedido-canal-detalhe">
        {erroDoDetalhe(q) ? (
          <ErroCarregar q={q} oque="o pedido" />
        ) : !p ? (
          <Spinner />
        ) : (
          <>
            <div className="c8-linha-acoes">
              <MarcaCanal canal={p.canal} />
              <div>
                <strong className="mono">Pedido {p.ext_pedido_id}</strong>
                <p className="c8-mudo">{NOME_CANAL[p.canal] ?? p.canal} · {p.conta_apelido}</p>
              </div>
            </div>

            {p.pendencia && (
              <div className="c8-aviso alerta" role="alert" data-testid="pedido-pendencia">
                <div className="c8-pilha">
                  <div>
                    <Warning className="ic" weight="fill" aria-hidden="true" /> <b>{p.pendencia}</b>
                    <p className="c8-mudo">{PENDENCIA_ACAO[p.pendencia_codigo ?? ""] ?? "O pedido ficou incompleto no Nitrous."}</p>
                  </div>
                  <div className="c8-linha-acoes">
                    {p.pendencia_codigo === "item_sem_vinculo" && can("canais.anuncios.editar") && semVinculo && (
                      <Link className="btn primary cel-bt" to="/canais/anuncios" search={{ busca: semVinculo.anuncio } as never} onClick={onFechar} data-testid="pedido-vincular-item">
                        <LinkIcon aria-hidden="true" />
                        Vincular item
                      </Link>
                    )}
                    {can("canais.sincronizar") && (
                      <Button type="button" className="cel-bt" carregando={tentar.isPending} onClick={() => tentar.mutate(p)} data-testid="pedido-tentar">
                        Tentar novamente
                      </Button>
                    )}
                  </div>
                </div>
              </div>
            )}

            {p.numero_venda !== null && p.pedido_id && (
              <div className="c8-aviso" role="note">
                Importado como a venda{" "}
                <Link to="/vendas/$id" params={{ id: p.pedido_id }} onClick={onFechar} className="c8-link-inline">
                  <b>nº {p.numero_venda}</b>
                </Link>
                , na situação <b>{p.situacao || "—"}</b>.
              </div>
            )}

            <dl className="cel-cartao cel-dados">
              <div><dt>Cliente</dt><dd>{p.cliente_nome || p.comprador}</dd></div>
              <div><dt>Comprador no canal</dt><dd>{p.comprador}</dd></div>
              <div><dt>Status no canal</dt><dd>{rotuloStatus(p.status_canal)}</dd></div>
              <div><dt>Comprado em</dt><dd>{diaHoraBR(p.criado_no_canal_em)}</dd></div>
            </dl>

            <Secao titulo="Itens">
              <ul className="cel-cartao lp-lista" aria-label="Itens do pedido">
                {p.itens.map((i, n) => (
                  <LinhaProduto
                    key={n}
                    foto={i.foto_id}
                    nome={<b>{i.item_nome || i.titulo || i.anuncio}</b>}
                    secundaria={juntar(i.sku ? <span className="mono">{i.sku}</span> : "sem SKU", i.variacao, <>anúncio <span className="mono">{i.anuncio}</span></>)}
                    colunas={[
                      { titulo: "Quantidade", valor: i.qtd },
                      { titulo: "Preço", valor: fmt.valorUnit(i.preco) },
                      { titulo: "Total", valor: brl(i.total ?? "0") },
                    ]}
                  >
                    {!i.item_id && <div><Selo tom="wait">Sem vínculo</Selo></div>}
                  </LinhaProduto>
                ))}
              </ul>
            </Secao>

            <Secao titulo="Andamento">
              <ol className="cv-tl" data-testid="pedido-linha-tempo">
                {(p.linha_do_tempo ?? []).length === 0 && <li className="off"><Circle className="ic" aria-hidden="true" /><div>Sem eventos ainda</div></li>}
                {(p.linha_do_tempo ?? []).map((e, n) => (
                  <li key={n} className={e.nivel === "erro" ? "err" : e.nivel === "aviso" ? "warn" : "ok"}>
                    {e.nivel === "info" ? <CheckCircle className="ic" weight="fill" aria-hidden="true" /> : <Warning className="ic" weight="fill" aria-hidden="true" />}
                    <div>{e.mensagem}</div>
                    <time>{diaHoraBR(e.em)}</time>
                  </li>
                ))}
              </ol>
            </Secao>

            <div className="c8-bloco" data-testid="pedido-nfe" data-nfe={p.nfe}>
              <div className="c8-item-topo">
                <b>NF-e</b>
                {nfe && <Selo tom={nfe.tom}>{nfe.texto}</Selo>}
              </div>
              {p.nota_numero !== null && <p className="c8-mudo">Nota nº {p.nota_numero}{p.nota_status ? ` · ${p.nota_status}` : ""}</p>}
              {p.nfe_enviada_em && <p className="c8-mudo">Enviada ao canal em {diaHoraBR(p.nfe_enviada_em)}</p>}
              {p.nfe_erro && <p className="erro-txt">{p.nfe_erro}</p>}
              <p className="c8-mudo">A nota é emitida com o intermediador do canal e o atendimento «operação não presencial, pela Internet».</p>
            </div>

            <Secao titulo="Valores do canal">
              <dl className="cel-cartao cel-dados">
                <div><dt>Mercadorias</dt><dd>{brl(p.bruto)}</dd></div>
                <div><dt>Frete pago pelo comprador</dt><dd>{brl(p.frete_comprador)}</dd></div>
                <div><dt>Comissão do canal</dt><dd data-tom="perigo">− {brl(p.comissao)}</dd></div>
                <div><dt>Tarifa fixa</dt><dd data-tom="perigo">− {brl(p.tarifa_fixa)}</dd></div>
                <div><dt>Frete pago pela empresa</dt><dd data-tom="perigo">− {brl(p.frete_vendedor)}</dd></div>
                <div><dt>Líquido</dt><dd><b>{brl(p.liquido)}</b></dd></div>
              </dl>
            </Secao>
          </>
        )}
      </div>
    </Folha>
  );
}

export function PedidosCanaisCelular() {
  const can = useCan();
  const busca = useSearch({ strict: false }) as { conta?: string; busca?: string };
  const permitido = can("canais.pedidos.ver");
  const contas = useContas(permitido && can("canais.ver"));
  const [filtro, setFiltro] = useState<FiltroPedidoCanal>("");
  const [texto, setTexto] = useState(String(busca.busca ?? ""));
  const [conta, setConta] = useState(busca.conta ?? "");
  const [filtrosAberto, setFiltrosAberto] = useState(false);
  const [contaRascunho, setContaRascunho] = useState(conta);
  const [pagina, setPagina] = useState(1);
  const [sel, setSel] = useState<string[]>([]);
  const [aberto, setAberto] = useState<string | null>(null);
  const [lote, setLote] = useState<{ id: string; pulados: { pedido_id: string; motivo: string }[] } | null>(null);
  const q = useDebouncedValor(texto.trim(), 300);
  const lista = usePedidosCanaisQuery(filtro, q, conta, pagina, permitido);
  useReiniciarAoTrocar([filtro, q, conta], () => {
    setPagina(1);
    setSel([]);
  });

  const itens = lista.data?.items ?? [];
  const total = lista.data?.total ?? 0;
  const faturar = useFaturarPedidos();
  const importar = useImportarPedidosCanais(contas.data ?? [], conta);
  const podeFaturar = can("canais.pedidos.faturar") && can("fiscal.notas.emitir");
  const elegiveis = itens.filter(pedidoElegivelNfe);
  const marcaTodos = elegiveis.length > 0 && elegiveis.every((p) => sel.includes(p.id));
  const temContas = (contas.data?.length ?? 0) > 1;
  const contaNome = (contas.data ?? []).find((c) => c.id === conta)?.apelido;

  async function emitir() {
    try {
      const r = await faturar.mutateAsync(sel);
      setLote({ id: r.lote_id, pulados: r.pulados });
      setSel([]);
    } catch {
      // melhor-esforço: o aviso já saiu pelo toast
    }
  }

  if (!permitido) {
    return (
      <div className="c8-cel">
        <Tela nome="canais-pedidos" topo={<header className="cel-topo"><div className="cel-topo-titulo"><h1>Pedidos dos canais</h1></div></header>}>
          <Empty title="Sem acesso a esta tela" text="Solicite ao administrador da empresa a permissão de ver os canais de venda." />
        </Tela>
      </div>
    );
  }

  return (
    <div className="c8-cel">
      <Tela
        nome="canais-pedidos"
        topo={
          sel.length > 0 ? (
            <TopoSelecao
              titulo={`${sel.length} ${plural(sel.length, "pedido selecionado", "pedidos selecionados")}`}
              aoFechar={() => setSel([])}
              aoSelecionarTodos={podeFaturar && elegiveis.length > 0 ? () => setSel(marcaTodos ? [] : elegiveis.map((p) => p.id)) : undefined}
              rotuloTodos={marcaTodos ? "Limpar" : "Selecionar todos"}
            />
          ) : (
            <header className="cel-topo">
              <div className="cel-topo-titulo">
                <h1>Pedidos dos canais</h1>
                {contaNome && <p className="cel-topo-sub">{contaNome}</p>}
              </div>
              {can("canais.sincronizar") && (
                <button
                  type="button"
                  className="cel-topo-bt"
                  aria-label="Buscar pedidos agora"
                  disabled={importar.isPending}
                  onClick={() => importar.mutate()}
                  data-testid="importar-pedidos"
                >
                  <ArrowsClockwise aria-hidden="true" />
                </button>
              )}
            </header>
          )
        }
        rodape={
          sel.length > 0 && podeFaturar ? (
            <div className="cel-rodape" data-testid="canais-barra-lote">
              <p className="cel-rodape-resumo">
                <span>Selecionados</span>
                <strong>{sel.length} {plural(sel.length, "pedido", "pedidos")}</strong>
              </p>
              <Button type="button" className="cel-bt primary alto" carregando={faturar.isPending} onClick={() => void emitir()} data-testid="canais-emitir-lote">
                <Receipt aria-hidden="true" />
                Emitir NF-e e enviar ao canal
              </Button>
            </div>
          ) : undefined
        }
      >
        <ErroApoio consultas={[[contas, OQUE.contasCanais]]} />

        <div className="cel-busca" role="search">
          <MagnifyingGlass className="cel-busca-lupa" aria-hidden="true" />
          <ComMicrofone aoTexto={setTexto}>
            <input
              type="search"
              enterKeyHint="search"
              autoComplete="off"
              value={texto}
              onChange={(e) => setTexto(e.target.value)}
              placeholder="Comprador, número ou produto"
              aria-label="Buscar pedidos"
              data-testid="pedidos-busca"
            />
          </ComMicrofone>
          {texto && (
            <button type="button" className="cel-topo-bt" aria-label="Limpar busca" onClick={() => setTexto("")}>
              <X aria-hidden="true" />
            </button>
          )}
          {temContas && (
            <button
              type="button"
              className={`cel-topo-bt ${conta ? "ativo" : ""}`}
              aria-label={conta ? "Filtros (1)" : "Filtros"}
              onClick={() => {
                setContaRascunho(conta);
                setFiltrosAberto(true);
              }}
            >
              <Funnel aria-hidden="true" weight={conta ? "fill" : "regular"} />
            </button>
          )}
        </div>

        <div className="c8-pilulas-rolo">
          <div className="cp-chips" role="group" aria-label="Filtro dos pedidos">
            {FILTROS_PEDIDOS_CANAIS.map((f) => (
              <button
                key={f.v}
                type="button"
                className={`cp-chip ${filtro === f.v ? "on" : ""}`}
                aria-pressed={filtro === f.v}
                onClick={() => setFiltro(f.v)}
                data-testid={`pedidos-filtro-${f.v || "todos"}`}
              >
                {f.t}
              </button>
            ))}
          </div>
        </div>

        <ListaCelular
          consulta={lista}
          oque="os pedidos"
          rotulo="Pedidos dos canais"
          itens={itens}
          chave={(p) => p.id}
          grupos={porData<Pedido>((p) => diaISO(p.criado_no_canal_em ?? undefined), (p) => p.bruto)}
          classeDaLista="lp-lista"
          vazio={
            <Empty
              icon={<ShoppingBag />}
              title={filtro || q ? "Nenhum pedido com esse filtro" : "Nenhum pedido importado ainda"}
              text={filtro || q ? "Altere o filtro ou a busca." : "Os pedidos pagos dos canais conectados são recebidos aqui e convertidos em vendas do Nitrous."}
            />
          }
          linha={(p) => {
            const n = nfeDoPedido(p);
            const pode = elegiveis.some((e) => e.id === p.id);
            const primeiro = p.itens[0];
            const tituloProduto = primeiro?.item_nome || primeiro?.titulo || `Pedido ${p.ext_pedido_id}`;
            const quantidadeTexto = String(p.itens.length);
            return (
              <LinhaProduto
                data-testid="pedido-canal-linha"
                data-ext={p.ext_pedido_id}
                foto={primeiro?.foto_id}
                marca={
                  <label className="c8-check-wrap">
                    <input
                      type="checkbox"
                      aria-label={`Selecionar o pedido ${p.ext_pedido_id}`}
                      disabled={!pode || !podeFaturar}
                      checked={sel.includes(p.id)}
                      onChange={(e) => setSel(e.target.checked ? [...sel, p.id] : sel.filter((x) => x !== p.id))}
                    />
                  </label>
                }
                nome={
                  <button type="button" className="c8-lp-btn" onClick={() => setAberto(p.id)}>
                    {tituloProduto}
                  </button>
                }
                secundaria={juntar(
                  NOME_CANAL[p.canal] ?? p.canal,
                  p.cliente_nome || p.comprador,
                  <span className="mono">{p.ext_pedido_id}</span>,
                  p.pedido_id && p.numero_venda !== null ? (
                    <Link to="/vendas/$id" params={{ id: p.pedido_id }} className="c8-link-inline">
                      Venda nº {p.numero_venda}
                    </Link>
                  ) : null,
                )}
                colunas={[
                  { titulo: "Quantidade", valor: quantidadeTexto },
                  { titulo: "Total", valor: brl(p.bruto) },
                ]}
              >
                <div className="c8-linha-acoes" style={{ marginTop: 6 }}>
                  {p.pendencia ? <Selo tom="wait">Pendência</Selo> : <Selo tom={n.tom}>{n.texto}</Selo>}
                  <span className="c8-mudo">{rotuloStatus(p.status_canal)}</span>
                </div>
              </LinhaProduto>
            );
          }}
        />
        {total > POR_PAGINA && <Paginas pagina={pagina} total={total} aoMudar={setPagina} />}
      </Tela>

      <FolhaDeFiltros
        aberta={filtrosAberto}
        titulo="Filtrar por conta"
        onFechar={() => setFiltrosAberto(false)}
        onLimpar={() => {
          setContaRascunho("");
          setConta("");
          setFiltrosAberto(false);
        }}
        onAplicar={() => {
          setConta(contaRascunho);
          setFiltrosAberto(false);
        }}
      >
        <Field label="Conta do canal">
          <Select
            value={contaRascunho}
            onChange={(e) => setContaRascunho(e.target.value)}
            placeholder="Todas as contas"
            options={(contas.data ?? []).map((c) => ({ value: c.id, label: c.apelido }))}
            aria-label="Conta"
          />
        </Field>
      </FolhaDeFiltros>

      <DetalhePedidoFolha id={aberto} onFechar={() => setAberto(null)} />
      <ResultadoLoteFolha id={lote?.id ?? null} pulados={lote?.pulados ?? []} onFechar={() => setLote(null)} />
    </div>
  );
}
