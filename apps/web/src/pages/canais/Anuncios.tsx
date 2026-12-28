import { msgErro } from "../../lib/erro";
import { useDebouncedValor } from "../../lib/debounce";
import { ArrowSquareOut, ArrowsClockwise, DotsThree, DownloadSimple, Info, LinkSimple, MagnifyingGlass, Package, Pause, Play, Plus, Tag, Warning, X } from "@phosphor-icons/react";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate, useSearch } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import { brl, digits, diaHoraBR } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { FotoProduto } from "../../ui/FotoProduto";
import { Button, Drawer, Empty, Field, Input, Popover, Select, Spinner, Switch, useToast, ThAcoes } from "../../ui/ui";
import { ErroApoio, ErroOpcoes, opcoesFalharam } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { linkWeb } from "../../lib/links";
import { BuscaSelect } from "../itens/comum";
import { type Anuncio, CanaisPagina, MarcaCanal, Selo, POR_PAGINA, Paginas, useContas } from "./comum";
import { PublicarAnuncio } from "./Publicar";
import { useReiniciarAoTrocar } from "../../lib/useReiniciarAoTrocar";
import { CelulaProduto } from "../../ui/LinhaProduto";
import { ComMicrofone } from "../../ui/Microfone";

// CV-06: aba «Anúncios». Lista com a situação de cada anúncio, ações em lote, importação e a gaveta de vínculo com o produto.

const FILTROS = [
  { v: "", t: "Todos" },
  { v: "vinculados", t: "Vinculados" },
  { v: "sem_vinculo", t: "Precisam de vínculo" },
  { v: "conflitos", t: "Conflitos" },
  { v: "preco_divergente", t: "Preço divergente ou abaixo da margem" },
  { v: "pausados", t: "Pausados" },
] as const;
type Filtro = (typeof FILTROS)[number]["v"];

const SITUACAO: Record<Anuncio["situacao"], { t: string; tom: "ok" | "wait" | "cancel" | "draft" }> = {
  ok: { t: "Sincronizado", tom: "ok" },
  sync_pausada: { t: "Sincronização pausada", tom: "draft" },
  conflito: { t: "Conflito de SKU", tom: "cancel" },
  precisa_vinculo: { t: "Precisa de vínculo", tom: "wait" },
  abaixo_margem: { t: "Abaixo da margem", tom: "cancel" },
  preco_divergente: { t: "Preço divergente", tom: "wait" },
};

type ProdutoBusca = { id: string; nome: string; codigo: string; foto_id?: string | null; codigo_barras: string };
// acao-sem-aviso:ok é a busca do BuscaSelect (ui/BuscaCampo.tsx), que já trata a rejeição e avisa «Não foi possível buscar agora»
const buscarProdutos = async (q: string): Promise<ProdutoBusca[]> => {
  const r = await api.call(api.client.GET("/produtos", { params: { query: { q, per_page: 10, ativo: "true" } } }));
  return r.items.map((i) => ({ id: i.id, nome: i.nome, codigo: i.codigo, codigo_barras: i.codigo_barras, foto_id: i.foto_id }));
};

type ItemVinculo = { id: string; nome: string; foto_id?: string | null };

function SeletorProduto({ rotulo, atual, onPick }: { rotulo: string; atual: ItemVinculo | null; onPick: (p: ProdutoBusca | null) => void }) {
  return (
    <div className="cv-produto">
      {atual ? (
        <div className="cv-prod-sel" data-testid="vinculo-produto-atual">
          <FotoProduto id={atual.foto_id} w={96} className="cp-foto-mini" />
          <b>{atual.nome}</b>
          <button className="icon-btn" onClick={() => onPick(null)} aria-label={`Remover o produto de ${rotulo}`}><X className="ic" /></button>
        </div>
      ) : (
        <BuscaSelect<ProdutoBusca> label={`Produto para ${rotulo}`} placeholder="Buscar por nome, código ou código de barras" buscar={buscarProdutos} exato={(p, q) => p.codigo_barras === q || p.codigo === q} onPick={onPick} render={(p) => <CelulaProduto foto={p.foto_id}><b>{p.nome}</b> <small className="mono">{p.codigo}</small></CelulaProduto>} />
      )}
    </div>
  );
}

type EstadoVar = { item: ItemVinculo | null; enviar: boolean };

export function VincularDrawer({ id, onFechar }: { id: string | null; onFechar: () => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  // fechada, a gaveta mantém o último anúncio na tela enquanto desliza para fora
  const [ultimo, setUltimo] = useState<string | null>(null);
  useEffect(() => { if (id) setUltimo(id); }, [id]);
  const alvo = id ?? ultimo;
  const q = useQuery({ queryKey: ["canais", "anuncio", alvo], enabled: !!alvo, queryFn: () => api.call(api.client.GET("/canais/anuncios/{id}", { params: { path: { id: alvo! } } })) });
  const a = q.data;
  const [item, setItem] = useState<ItemVinculo | null>(null);
  const [vars, setVars] = useState<Record<string, EstadoVar>>({});
  const [estoque, setEstoque] = useState(true);
  const [preco, setPreco] = useState(false);
  const [fixo, setFixo] = useState("");
  const [qtdFixa, setQtdFixa] = useState("");
  const [erro, setErro] = useState("");
  useEffect(() => {
    if (!a) return;
    setItem(a.item_id ? { id: a.item_id, nome: a.item_nome || a.item_codigo || "Produto", foto_id: a.foto_id } : null);
    setVars(Object.fromEntries((a.variacoes ?? []).map((v) => [v.id, { item: v.item_id ? { id: v.item_id, nome: v.item_nome || v.item_codigo || "Produto", foto_id: v.foto_id } : null, enviar: v.enviar }])));
    setEstoque(a.envia_estoque);
    setPreco(a.envia_preco);
    setFixo(a.preco_fixo ?? "");
    setQtdFixa(a.qtd_fixa !== undefined && a.qtd_fixa !== null ? String(a.qtd_fixa) : "");
    setErro("");
  }, [a]);
  const temVariacoes = (a?.variacoes ?? []).length > 0;
  const salvar = useMutation({
    mutationFn: async () => {
      if (!a) return;
      await api.call(api.client.PUT("/canais/anuncios/{id}/vinculo", {
        params: { path: { id: a.id } },
        body: temVariacoes
          ? { variacoes: (a.variacoes ?? []).map((v) => ({ variacao_id: v.id, item_id: vars[v.id]?.item?.id, enviar: vars[v.id]?.enviar ?? true })) }
          : { item_id: item?.id },
      }));
      await api.call(api.client.PUT("/canais/anuncios/{id}/regras", { params: { path: { id: a.id } }, body: { envia_estoque: estoque, envia_preco: preco, preco_fixo: fixo.trim() || undefined, qtd_fixa: qtdFixa.trim() === "" ? undefined : Number(qtdFixa) } }));
    },
    onSuccess: () => { toast("Anúncio vinculado. O estoque passa a ser enviado ao canal."); qc.invalidateQueries({ queryKey: ["canais"] }); onFechar(); },
    onError: (e) => setErro(msgErro(e)),
  });
  const automatico = useMutation({
    mutationFn: () => api.call(api.client.PUT("/canais/anuncios/{id}/vinculo", { params: { path: { id: a!.id } }, body: { automatico: true } })),
    onSuccess: () => { toast("Vínculo automático por SKU refeito."); qc.invalidateQueries({ queryKey: ["canais"] }); },
    onError: (e) => setErro(msgErro(e)),
  });
  return (
    <Drawer open={!!id} onClose={onFechar} label="Vincular anúncio a um produto">
      <div className="cv-drawer" data-testid="vincular-anuncio">
        {!a ? <div className="cv-dr-centro">{q.isError ? <p>Não foi possível carregar o anúncio.</p> : <Spinner />}</div> : (
          <>
            <header className="drawer-head">
              <div className="row1">
                <MarcaCanal canal={a.canal} />
                <div className="cv-dr-tit"><h2>Vincular a um produto</h2><p>{a.titulo}</p></div>
                <div className="tools"><button className="icon-btn" onClick={onFechar} aria-label="Fechar"><X className="ic" /></button></div>
              </div>
            </header>
            <div className="drawer-body cv-dr-corpo">
              <dl className="cv-kv">
                <div><dt>Anúncio</dt><dd className="mono">{a.ext_id}</dd></div>
                <div><dt>Preço no canal</dt><dd className="num">{a.preco_canal ? brl(a.preco_canal) : "—"}</dd></div>
                <div><dt>SKU</dt><dd className="mono">{a.sku || "sem SKU"}</dd></div>
                <div><dt>Conta</dt><dd>{a.conta_apelido}</dd></div>
              </dl>
              {a.vinculo === "divergente" && <div className="cv-callout perigo" role="alert"><Warning className="ic" weight="fill" /><div><b>Conflito.</b> {a.vinculo_motivo || "O SKU do anúncio aparece em mais de um produto. Selecione o correto."}</div></div>}
              {temVariacoes ? (
                <>
                  <div className="cv-callout"><Info className="ic" /><div>O anúncio tem {a.variacoes!.length} variações. Selecione o produto de cada uma, ou deixe a variação fora da sincronização.</div></div>
                  <ul className="cv-vars">
                    {a.variacoes!.map((v) => (
                      <li key={v.id} data-testid="vinculo-variacao">
                        <div className="cv-var-cab"><div><b>Variação <span className="mono">{v.ext_variacao_id}</span></b><small>{v.sku ? <span className="mono">{v.sku}</span> : "sem SKU"}{v.qtd_canal !== undefined && v.qtd_canal !== null ? ` · ${v.qtd_canal} no canal` : ""}</small></div>
                          <label className="cv-sw"><Switch checked={vars[v.id]?.enviar ?? true} onChange={(x) => setVars({ ...vars, [v.id]: { item: vars[v.id]?.item ?? null, enviar: x } })} label={`Enviar a variação ${v.ext_variacao_id}`} /><span>Enviar</span></label></div>
                        {(vars[v.id]?.enviar ?? true) && <SeletorProduto rotulo={`a variação ${v.ext_variacao_id}`} atual={vars[v.id]?.item ?? null} onPick={(p) => setVars({ ...vars, [v.id]: { item: p ? { id: p.id, nome: p.nome, foto_id: p.foto_id } : null, enviar: true } })} />}
                      </li>
                    ))}
                  </ul>
                </>
              ) : (
                <Field como="grupo" label="Produto no Nitrous" hint={a.saldo_nitrous !== undefined && a.saldo_nitrous !== null && item ? `Saldo de ${a.saldo_nitrous} na loja da conta.` : "Busque pelo nome, código ou código de barras."}>
                  <SeletorProduto rotulo="este anúncio" atual={item} onPick={(p) => setItem(p ? { id: p.id, nome: p.nome, foto_id: p.foto_id } : null)} />
                </Field>
              )}
              <div className="cv-regras">
                <div className="cv-regra"><div><b>Enviar o estoque deste anúncio</b><small>O saldo do produto na loja da conta, menos a reserva de segurança.</small></div><Switch checked={estoque} onChange={setEstoque} label="Enviar estoque" /></div>
                <div className="cv-regra"><div><b>Enviar o preço deste anúncio</b><small>Pela regra de preço da conta (tabela, ajuste e margem mínima).</small></div><Switch checked={preco} onChange={setPreco} label="Enviar preço" /></div>
                <div className="cv-grid2">
                  <Field label="Preço fixo (opcional)" hint="Substitui o cálculo."><Input kind="moeda" value={fixo} onChange={(e) => setFixo(e.target.value)} placeholder="Ex.: 149,90" /></Field>
                  <Field label="Quantidade fixa (opcional)" hint="Só na regra de estoque reservado."><Input kind="inteiro" value={qtdFixa} onChange={(e) => setQtdFixa(digits(e.target.value))} placeholder="Ex.: 5" /></Field>
                </div>
              </div>
              {a.vinculo_origem === "manual" && <button className="btn sm" onClick={() => automatico.mutate()} disabled={automatico.isPending}><LinkSimple className="ic" />Voltar ao vínculo automático por SKU</button>}
              {erro && <p className="cv-erro" role="alert">{erro}</p>}
            </div>
            <footer className="cv-dr-foot">
              <button className="btn" onClick={onFechar}>Cancelar</button>
              <Button className="primary" carregando={salvar.isPending} onClick={() => salvar.mutate()} data-testid="vinculo-salvar">Vincular</Button>
            </footer>
          </>
        )}
      </div>
    </Drawer>
  );
}

const SITUACAO_PUB: Record<string, { t: string; tom: "ok" | "wait" | "cancel" | "draft" }> = {
  pendente: { t: "Na fila", tom: "wait" }, enviando: { t: "Enviando", tom: "wait" }, publicada: { t: "Publicada", tom: "ok" }, falhou: { t: "Não publicado", tom: "cancel" },
};

/** Publicações em andamento ou que falharam: quem fechou a gaveta continua vendo o que aconteceu. */
function PublicacoesRecentes({ ativo }: { ativo: boolean }) {
  const q = useQuery({
    queryKey: ["canais", "publicacoes"],
    enabled: ativo,
    queryFn: () => api.call(api.client.GET("/canais/publicacoes", {})),
    refetchInterval: (query) => ((query.state.data ?? []).some((p) => p.estado === "pendente" || p.estado === "enviando") ? 3000 : 30_000),
  });
  const semana = Date.now() - 7 * 86_400_000;
  const lista = (q.data ?? []).filter((p) => p.estado === "pendente" || p.estado === "enviando" || (p.estado === "falhou" && new Date(p.criada_em).getTime() > semana)).slice(0, 5);
  // UX-27: sem isto a falha some calada, e a publicação que «Não publicou» deixava de aparecer para quem fechou a gaveta
  if (opcoesFalharam(q)) return <ErroOpcoes q={q} oque="as publicações recentes" />;
  if (lista.length === 0) return null;
  return (
    <section className="cv-pubs" aria-label="Publicações recentes" data-testid="publicacoes-recentes">
      {lista.map((p) => (
        <div key={p.id} className="cv-pubs-item" data-testid="publicacao-linha" data-estado={p.estado}>
          <MarcaCanal canal={p.canal} pequena /><b>{p.titulo}</b><span className="cv-sub">{diaHoraBR(p.criada_em)}</span>
          <Selo tom={SITUACAO_PUB[p.estado]?.tom ?? "draft"}>{SITUACAO_PUB[p.estado]?.t ?? p.estado}</Selo>
          {p.estado === "falhou" && p.erro && <small>{p.erro}</small>}
        </div>
      ))}
    </section>
  );
}

export function AnunciosCanais() {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const modo = useModoUI();
  const busca = useSearch({ strict: false }) as { conta?: string; busca?: string; publicar?: string };
  const nav = useNavigate();
  const [publicando, setPublicando] = useState<{ item: string | null } | null>(busca.publicar ? { item: busca.publicar } : null);
  useEffect(() => { if (busca.publicar) setPublicando({ item: busca.publicar }); }, [busca.publicar]);
  const contas = useContas(can("canais.ver"));
  const [filtro, setFiltro] = useState<Filtro>("");
  const [texto, setTexto] = useState(String(busca.busca ?? ""));
  const [conta, setConta] = useState(busca.conta ?? "");
  const [pagina, setPagina] = useState(1);
  const [sel, setSel] = useState<string[]>([]);
  const [aberto, setAberto] = useState<string | null>(null);
  const q = useDebouncedValor(texto.trim(), 300);
  const lista = useQuery({
    queryKey: ["canais", "anuncios", filtro, q, conta, pagina],
    enabled: can("canais.anuncios.ver"),
    queryFn: () => api.call(api.client.GET("/canais/anuncios", { params: { query: { filtro: filtro || undefined, busca: q || undefined, conta_id: conta || undefined, page: pagina, per_page: POR_PAGINA } } })),
    placeholderData: keepPreviousData,
    refetchInterval: 20_000,
  });
  useReiniciarAoTrocar([filtro, q, conta], () => { setPagina(1); setSel([]); });
  const itens = lista.data?.items ?? [];
  const total = lista.data?.total ?? 0;
  const editar = can("canais.anuncios.editar");
  const publicar = can("canais.anuncios.publicar") && (contas.data ?? []).some((c) => c.situacao === "conectada");
  const fecharPublicar = () => { setPublicando(null); if (busca.publicar) nav({ to: "/canais/anuncios", search: {} as never, replace: true }); };
  const importar = useMutation({
    mutationFn: () => Promise.all((contas.data ?? []).filter((c) => c.situacao === "conectada" && (!conta || c.id === conta)).map((c) => api.call(api.client.POST("/canais/anuncios/importar", { body: { conta_id: c.id } })))),
    onSuccess: () => { toast("Importação na fila. Os anúncios do canal são importados e vinculados pelo SKU."); qc.invalidateQueries({ queryKey: ["canais"] }); },
    onError: (e) => toast(msgErro(e)),
  });
  const lote = useMutation({
    mutationFn: ({ ids, acao }: { ids: string[]; acao: "estoque" | "preco" | "pausar" | "retomar" }) => api.call(api.client.POST("/canais/anuncios/lote", { body: { anuncio_ids: ids, acao } })),
    onSuccess: (r) => {
      toast(r.recusas?.length ? `${r.feitos} feitos; ${r.recusas.length} recusados: ${r.recusas[0]!.motivo}` : `${r.feitos} ${r.feitos === 1 ? "anúncio" : "anúncios"} na fila.`);
      setSel([]);
      qc.invalidateQueries({ queryKey: ["canais"] });
    },
    onError: (e) => toast(msgErro(e)),
  });
  const acaoLote = (acao: "estoque" | "preco" | "pausar" | "retomar", ids = sel) => lote.mutate({ ids, acao });
  const barra = (ids: string[]) => (
    <>
      <Button className="sm" onClick={() => acaoLote("estoque", ids)} data-testid="lote-estoque"><ArrowsClockwise className="ic" />Reenviar estoque</Button>
      <Button className="sm" onClick={() => acaoLote("preco", ids)}><Tag className="ic" />Reenviar preço</Button>
      <Button className="sm" onClick={() => acaoLote("pausar", ids)}><Pause className="ic" />Pausar</Button>
      <Button className="sm" onClick={() => acaoLote("retomar", ids)}><Play className="ic" />Retomar</Button>
    </>
  );
  const marcaTodos = itens.length > 0 && itens.every((a) => sel.includes(a.id));
  return (
    <CanaisPagina
      titulo="Anúncios"
      perm="canais.anuncios.ver"
      acoes={(editar || publicar) ? (
        <>
          {editar && <Button carregando={importar.isPending} onClick={() => importar.mutate()} data-testid="importar-anuncios"><DownloadSimple className="ic down" />Importar anúncios do canal</Button>}
          {publicar && <Button className="primary" onClick={() => setPublicando({ item: null })} data-testid="publicar-produto"><Plus className="ic plus" />Publicar produto</Button>}
        </>
      ) : undefined}
    >
      <ErroApoio consultas={[[contas, OQUE.contasCanais]]} />
      <PublicacoesRecentes ativo={can("canais.anuncios.ver") || can("canais.anuncios.publicar")} />
      <div className="cv-barra">
        <div className="seg cv-seg" role="group" aria-label="Filtro dos anúncios">
          {FILTROS.map((f) => <button key={f.v} aria-pressed={filtro === f.v} onClick={() => setFiltro(f.v)} data-testid={`anuncios-filtro-${f.v || "todos"}`}>{f.t}</button>)}
        </div>
      </div>
      <div className="cv-barra">
        <label className="cv-busca"><MagnifyingGlass className="ic" aria-hidden /><ComMicrofone aoTexto={setTexto}><input value={texto} onChange={(e) => setTexto(e.target.value)} placeholder="Título, código do anúncio ou SKU" aria-label="Buscar anúncios" data-testid="anuncios-busca" /></ComMicrofone></label>
        {(contas.data?.length ?? 0) > 1 && <Select value={conta} onChange={(e) => setConta(e.target.value)} placeholder="Todas as contas" options={(contas.data ?? []).map((c) => ({ value: c.id, label: c.apelido }))} aria-label="Conta" />}
      </div>
      {lista.isLoading ? <Spinner /> : lista.isError ? <Empty title="Não foi possível carregar os anúncios" text="Tente novamente em instantes." /> : itens.length === 0 ? (
        <Empty
          icon={<Package />}
          title={filtro || q ? "Nenhum anúncio com esse filtro" : "Nenhum anúncio importado ainda"}
          text={filtro || q ? "Altere o filtro ou a busca." : "Importe os anúncios do canal: cada um é vinculado ao produto de mesmo SKU."}
          action={editar && !filtro && !q ? <Button className="primary" carregando={importar.isPending} onClick={() => importar.mutate()}><DownloadSimple className="ic" />Importar anúncios do canal</Button> : undefined}
        />
      ) : (
        <>
          <TabelaResponsiva rotulo="Anúncios"
            className="table-wrap"
            reiniciar={`${filtro}${q}${conta}${pagina}`}
            lote={{ quantidade: sel.length, acoes: barra(sel), limpar: () => setSel([]) }}
            colunas={[
              { id: "sel", label: "Seleção", prioridade: 1, papel: "selecao" },
              { id: "anuncio", label: "Anúncio", prioridade: 1 },
              { id: "produto", label: "Produto no Nitrous", prioridade: 1 },
              { id: "preco", label: "Preço no canal", prioridade: 1 },
              { id: "estoque", label: "Estoque (saldo → enviado)", prioridade: 2 },
              { id: "sit", label: "Situação", prioridade: 1 },
              { id: "ac", label: "Ações", prioridade: 1, papel: "acoes" },
            ]}
          >
            <table className="an-lista" data-testid="anuncios-lista">
              <thead>
                <tr>
                  <th style={{ width: 36 }}><input type="checkbox" aria-label="Selecionar todos os anúncios" checked={marcaTodos} disabled={!editar} onChange={(e) => setSel(e.target.checked ? itens.map((a) => a.id) : [])} /></th>
                  <th>Anúncio</th><th>Produto no Nitrous</th><th className="r">Preço no canal</th><th>Estoque (saldo → enviado)</th><th>Situação</th><ThAcoes />
                </tr>
              </thead>
              <tbody>
                {itens.map((a) => {
                  const s = SITUACAO[a.situacao];
                  return (
                    <tr key={a.id} data-testid="anuncio-linha" data-ext={a.ext_id} data-situacao={a.situacao}>
                      <td><input type="checkbox" aria-label={`Selecionar o anúncio ${a.ext_id}`} disabled={!editar} checked={sel.includes(a.id)} onChange={(e) => setSel(e.target.checked ? [...sel, a.id] : sel.filter((x) => x !== a.id))} /></td>
                      <td><div className="cv-cel"><MarcaCanal canal={a.canal} pequena /><div><b className="cv-tit">{a.titulo}</b><small className="mono">{a.ext_id}{a.variacoes_total > 0 ? ` · ${a.variacoes_total} variações` : ""}</small></div></div></td>
                      <td>{a.item_nome ? <CelulaProduto foto={a.foto_id}><span>{a.item_nome}</span><small className="mono" style={{ display: "block" }}>{a.item_codigo}</small></CelulaProduto> : editar ? <button className="cv-lnk" onClick={() => setAberto(a.id)} data-testid="anuncio-vincular">Vincular a um produto</button> : <span className="muted">Sem vínculo</span>}</td>
                      <td className="r num"><b>{a.preco_canal ? brl(a.preco_canal) : "—"}</b>{a.preco_esperado && a.preco_status !== "ok" && <small className="cv-aviso-txt">Pela regra: {brl(a.preco_esperado)}</small>}</td>
                      <td className="num">{a.item_id ? `${a.saldo_nitrous ?? "—"} → ${a.qtd_enviada ?? "—"}` : "—"}</td>
                      <td><Selo tom={s.tom}>{s.t}</Selo>{a.estado_canal && a.estado_canal !== "ativo" && <small className="cv-sub">No canal: {a.estado_canal}</small>}</td>
                      <td className="cv-ac">
                        {editar && a.item_id && <button className="btn sm" onClick={() => setAberto(a.id)}>Editar vínculo</button>}
                        <Popover align="right" titulo="Ações do anúncio" trigger={({ toggle, ref, open }) => <button ref={ref} className="icon-btn" onClick={toggle} aria-expanded={open} aria-label={`Mais ações do anúncio ${a.ext_id}`}><DotsThree className="ic" weight="bold" /></button>}>
                          {(close) => (
                            <>
                              {editar && a.item_id && <button className="it" onClick={() => { close(); acaoLote("estoque", [a.id]); }}><ArrowsClockwise className="ic" />Reenviar estoque</button>}
                              {editar && a.item_id && <button className="it" onClick={() => { close(); acaoLote("preco", [a.id]); }}><Tag className="ic" />Recalcular e reenviar preço</button>}
                              {editar && <button className="it" onClick={() => { close(); acaoLote(a.sync_pausada ? "retomar" : "pausar", [a.id]); }}>{a.sync_pausada ? <Play className="ic" /> : <Pause className="ic" />}{a.sync_pausada ? "Retomar sincronização" : "Pausar sincronização"}</button>}
                              {linkWeb(a.permalink) && <a className="it" href={linkWeb(a.permalink)} target="_blank" rel="noreferrer noopener" onClick={close}><ArrowSquareOut className="ic" />Abrir no canal</a>}
                              {!editar && !linkWeb(a.permalink) && <div className="it muted" style={{ cursor: "default" }}>Sem ações disponíveis</div>}
                            </>
                          )}
                        </Popover>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </TabelaResponsiva>
          <Paginas pagina={pagina} total={total} aoMudar={setPagina} />
        </>
      )}
      {sel.length > 0 && modo !== "celular" && editar && (
        <div className="cv-bulk" role="toolbar" aria-label="Ações em lote" data-testid="anuncios-barra-lote">
          <span><b>{sel.length}</b> {sel.length === 1 ? "selecionado" : "selecionados"}</span>
          {barra(sel)}
          <button className="btn ghost sm" onClick={() => setSel([])}>Limpar</button>
        </div>
      )}
      <VincularDrawer id={aberto} onFechar={() => setAberto(null)} />
      {publicar && <PublicarAnuncio aberto={!!publicando} itemInicial={publicando?.item} onFechar={fecharPublicar} />}
    </CanaisPagina>
  );
}
