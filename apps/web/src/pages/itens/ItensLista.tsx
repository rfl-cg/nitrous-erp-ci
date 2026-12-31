import { usePrefLocal } from "../../lib/prefs-local";
import { doEndereco } from "../../lib/filtro-endereco";
import { RodapePaginacao } from "../../ui/Paginacao";
import { useConfigGerais, useRegistrosPorPagina } from "../../lib/gerais";
import { type Schemas } from "@nitrous/api-client";
import {
  ArrowSquareOut,
  BookOpenText,
  CurrencyCircleDollar,
  FolderSimple,
  Package,
  PencilSimple,
  Plus,
  Printer,
  SlidersHorizontal,
  Tag,
  FileCode,
  UploadSimple,
  Wrench,
  X,
} from "@phosphor-icons/react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { brl, dataBR } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { BarraMassa, MenuMassa } from "../../ui/BarraMassa";
import { Drawer, Empty, Popover, Spinner, ThAcoes, ThOrdenavel } from "../../ui/ui";
import { gatilhoMais } from "../../ui/GatilhoMais";
import { useExportarLista } from "../../ui/useExportarLista";
import { ItensExportar } from "../../ui/ItensExportar";
import { LinhasDaTabela } from "../../ui/LinhasDaTabela";
import { EstadoDaTela, useEstadoDaTela, useReiniciarNaTela, VistaPorModo } from "../../lib/estado-da-tela";
import { SEM_SELECAO, type EstadoSelecao } from "../../ui/celular/selecao";
import { VisoresDaTela } from "../../ui/celular/VisorFoto";
import { ChipFiltro } from "../../ui/ChipFiltro";
import { ChipTexto } from "../../ui/ChipTexto";
import { opcoesCampoExtra, ValorCampoExtra } from "../cadastros/FiltroCampoExtra";
import { FornecedorFiltro } from "../../ui/FornecedorFiltro";
import { ColunasMenu } from "../../ui/ColunasMenu";
import { AvisoAtualizar, ErroApoio, ErroCarregar, erroDoDetalhe } from "../../ui/ErroCarregar";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { LinkLinha } from "../../ui/LinkLinha";
import { useModoUI } from "../../shell/modo-ui";
import { TabelaResponsiva, type ColunaResponsiva, col5Cel } from "../../ui/ListaCartoes";
import { AjustarPrecosModal, AjustarProdutosModal } from "./Auxiliares";
import { CatalogoModal } from "./Catalogo";
import { useTagsProduto } from "../marketing/Etiquetas";
import { MenuTagsLote } from "./TagsLote";
import { classeEstoque, ItensTabs, nomeGrupo, PERM_VER_CUSTO, TIPOS, useExtras, useGrupos, useTabelas, type TipoItemRota } from "./comum";
import {
  lerCamposExtrasFiltro,
  useAcoesMassaItens,
  VAZIO_FILTROS_ITENS,
  type FiltrosItens,
} from "./itens-lista-dados";
import { OQUE } from "../../lib/nomes-apoio";
import { useLojas } from "../../lib/listas-apoio";
import { useBuscaNoFiltro } from "../../lib/debounce";
import { parseNum, qtd, virgula } from "../../lib/numeros";
import { useAtalhosLista } from "../../lib/atalhos";
import { FotoProduto } from "../../ui/FotoProduto";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";

const ProdutosCelular = lazy(() => import("./celular/ProdutosCelular"));

/** O chip de um campo extra: sim/não e listas são uma escolha; os demais, texto. */
function ChipCampo({ campo, valor, aoAplicar }: { campo: Schemas["CampoExtra"]; valor: string; aoAplicar: (v: string) => void }) {
  const opcoes = opcoesCampoExtra(campo);
  return opcoes ? <ChipFiltro rotulo={campo.nome} valor={valor} opcoes={opcoes} aoEscolher={aoAplicar} alturaMax={320} comTitulo ausente="…" /> : <ChipTexto rotulo={campo.nome} valor={valor} aoAplicar={aoAplicar} />;
}

/** Os demais campos extras num formulário só; o que está digitado vale ao tocar em «Filtrar». */
function FormCamposExtras({ campos, valores, aoAplicar }: { campos: Schemas["CampoExtra"][]; valores: Record<string, string>; aoAplicar: (v: Record<string, string>) => void }) {
  const [digitado, setDigitado] = useState(() => Object.fromEntries(campos.map((c) => [c.id, valores[c.id] ?? ""])));
  return (
    <form style={{ padding: 6, width: 260, display: "grid", gap: 8, maxHeight: 320, overflow: "auto" }} onSubmit={(e) => (e.preventDefault(), aoAplicar(Object.fromEntries(Object.entries(digitado).map(([id, v]) => [id, v.trim()]))))}>
      {campos.map((c) => (
        <label key={c.id} style={{ display: "grid", gap: 4 }}>
          <small className="muted">{c.nome}</small>
          <ValorCampoExtra campo={c} data valor={digitado[c.id] ?? ""} onChange={(v) => setDigitado((d) => ({ ...d, [c.id]: v }))} rotulo={c.nome} />
        </label>
      ))}
      <button className="btn">Filtrar</button>
    </form>
  );
}

type Filtros = FiltrosItens;
const vazio: Filtros = VAZIO_FILTROS_ITENS;

// a página é guardada no estado da tela: a busca não a grava por efeito, para a troca de vista não voltar à primeira
const semPagina = () => undefined;

export function ItensLista({ rota }: { rota: TipoItemRota }) {
  if (rota !== "produtos") return <ItensListaDesktop rota={rota} />;
  // o estado e a foto aberta ficam acima das duas vistas: girar o aparelho ou estreitar a janela não descarta nada
  return (
    <EstadoDaTela>
      <VistaPorModo celular={<ProdutosCelular />} mesa={<ItensListaDesktop rota={rota} />} />
      <VisoresDaTela />
    </EstadoDaTela>
  );
}

function ItensListaDesktop({ rota }: { rota: TipoItemRota }) {
  const cfg = TIPOS[rota];
  const produto = rota === "produtos";
  const can = useCan();
  const nav = useNavigate();
  const modo = useModoUI();
  const busca = useRef<HTMLInputElement>(null);
  const lojas = useLojas();
  const grupos = useGrupos();
  const tagsProduto = useTagsProduto(produto);
  const tabelas = useTabelas();
  const extras = useExtras(cfg.tipo);
  // erro-silencioso: só decide se a coluna e o filtro de localização aparecem; sem a configuração a lista fica como com a chave desligada
  const gerais = useConfigGerais();
  const localizar = produto && !!gerais.data?.localizacao_estoque;

  // CEL-03: o Início do celular chega com ?situacao_estoque=abaixo_minimo&ativo=true e, se for o caso, &loja=
  const [f, setF] = useEstadoDaTela<Filtros>("itens:f", () => ({ ...vazio, situacao_estoque: doEndereco("situacao_estoque"), ativo: doEndereco("ativo"), loja_id: doEndereco("loja") }));
  const [q, setQ] = useEstadoDaTela("itens:q", "");
  const [sort, setSort] = useEstadoDaTela("itens:ordem", { campo: "nome", ordem: "asc" as "asc" | "desc" });
  // a página vale para os filtros em que foi escolhida: mudou o filtro (aqui ou na vista do celular), volta à primeira
  const filtrosDaPagina = JSON.stringify(f);
  const [pagina, setPagina] = useEstadoDaTela("itens:pagina", { n: 1, de: filtrosDaPagina });
  const page = pagina.de === filtrosDaPagina ? pagina.n : 1;
  const setPage = useCallback((n: number) => setPagina({ n, de: filtrosDaPagina }), [filtrosDaPagina, setPagina]);
  useEffect(() => {
    if (pagina.de !== filtrosDaPagina) setPagina({ n: 1, de: filtrosDaPagina });
  }, [pagina.de, filtrosDaPagina, setPagina]);
  const padrao = useRegistrosPorPagina();
  const [escolha, setPerPage] = useEstadoDaTela("itens:por-pagina", 0);
  const perPage = escolha || padrao;
  const [selecao, setSelecao] = useEstadoDaTela<EstadoSelecao>("itens:selecao", SEM_SELECAO);
  const sel = selecao.marcados;
  const setSel = useCallback(
    (novo: ReadonlySet<string> | ((atual: ReadonlySet<string>) => ReadonlySet<string>)) =>
      setSelecao((e) => {
        const marcados = typeof novo === "function" ? novo(e.marcados) : novo;
        return { ativa: marcados.size > 0, marcados };
      }),
    [setSelecao],
  );
  const [aberto, setAberto] = useEstadoDaTela<string | null>("itens:aberto", null);
  const [ajuste, setAjuste] = useEstadoDaTela("itens:ajuste", false);
  const [ajusteProdutos, setAjusteProdutos] = useEstadoDaTela("itens:ajuste-produtos", false);
  const [catalogo, setCatalogo] = useEstadoDaTela("itens:catalogo", false);
  const chaveCols = `nitrous:colunas:${rota}`;
  const [ocultas, setOcultas] = usePrefLocal<string[]>(chaveCols, [], (v): v is string[] => Array.isArray(v));

  useReiniciarNaTela("itens:filtros", rota, () => {
    setF(vazio);
    setQ("");
    setPage(1);
    setSel(new Set());
    setAberto(null);
  });

  // o filtro de texto segue a busca atrasada (a página segue o filtro, acima)
  useBuscaNoFiltro(q, setF, semPagina);

  useAtalhosLista({ busca, novo: can(`${cfg.perm}.criar`) ? () => nav({ to: `/itens/${rota}/novo` }) : undefined });

  const query = useMemo(() => {
    const o: Record<string, string | number> = { page, per_page: perPage, sort: sort.campo, order: sort.ordem };
    for (const [k, v] of Object.entries(f)) if (v && k !== "fornecedor_nome") o[k] = v;
    return o;
  }, [f, page, perPage, sort]);

  const lista = useQuery({
    queryKey: [rota, "lista", query],
    queryFn: () => api.call(api.client.GET(`/${rota}` as "/produtos", { params: { query: query as never } })),
    placeholderData: keepPreviousData,
  });
  // erro-silencioso: só os números dos atalhos de situação do estoque; sem eles os atalhos mostram «–», filtram igual e a lista tem o erro próprio
  const resumo = useQuery({
    queryKey: [rota, "resumo", f.loja_id],
    enabled: produto,
    queryFn: () => api.call(api.client.GET("/produtos/resumo", { params: { query: { loja_id: f.loja_id || undefined } } })),
  });

  const tabs = (tabelas.data ?? []).filter((t) => t.ativo);
  type Col = { id: string; label: string; sort?: string; r?: boolean; render: (p: Schemas["ItemResumo"]) => React.ReactNode };
  const todas: Col[] = [
    { id: "codigo", label: "Código", sort: "codigo", render: (p) => <span className="mono muted">{p.codigo}</span> },
    { id: "barras", label: "Cód. barras", render: (p) => <span className="mono muted">{p.codigo_barras || "—"}</span> },
    { id: "grupo", label: "Grupo", sort: "grupo", render: (p) => <span className="muted">{p.grupo_nome || "—"}</span> },
    ...(localizar ? [{ id: "localizacao", label: "Localização", sort: "localizacao", render: (p: Schemas["ItemResumo"]) => <span className="muted">{p.localizacao || "—"}</span> }] : []),
    ...(can(PERM_VER_CUSTO) ? [{ id: "custo", label: produto ? "Custo" : "Valor de custo", r: true, render: (p: Schemas["ItemResumo"]) => <span className="num muted">{brl(p.custo_final)}</span> }] : []),
    ...(produto
      ? tabs.map((t) => ({ id: `t:${t.id}`, label: t.nome, r: true, sort: t.padrao ? "valor" : undefined, render: (p: Schemas["ItemResumo"]) => <span className="num">{brl(p.precos[t.id])}</span> }))
      : [{ id: "valor", label: "Valor de venda", r: true, sort: "valor", render: (p: Schemas["ItemResumo"]) => <span className="num">{brl(p.valor_venda)}</span> }]),
    ...(produto
      ? [{ id: "estoque", label: "Estoque", r: true, sort: "estoque", render: (p: Schemas["ItemResumo"]) => <span className={`num ${classeEstoque(p.estoque, p.minimo)}`}>{qtd(p.estoque)} <small className="muted">{p.unidade_sigla}</small>{p.reservado != null && parseNum(p.reservado) !== 0 && <small className={parseNum(p.disponivel) < 0 ? "estq neg" : "muted"} data-testid="disponivel-lista"> · disp. {qtd(p.disponivel)}</small>}</span> }]
      : []),
    { id: "criado_em", label: "Cadastrado em", sort: "criado_em", render: (p) => <span className="num muted">{dataBR(p.criado_em)}</span> },
  ];
  const padraoOcultas = ["barras", "grupo", "criado_em"];
  const colunas = todas.filter((c) => !(ocultas.length ? ocultas : padraoOcultas).includes(c.id));
  const itens = lista.data?.items ?? [];
  const primeiraTabela = colunas.find((c) => c.id.startsWith("t:"))?.id;
  const total = lista.data?.total ?? 0;

  const { massa, propsMassa, confirmNode } = useAcoesMassaItens(rota, sel, () => setSel(new Set()));

  const { exportar, baixando, node: exportacaoNode } = useExportarLista({ rota, sort, f, ignorar: ["fornecedor_nome"] });

  const ordenar = (campo?: string) => {
    if (!campo) return;
    setSort((s) => ({ campo, ordem: s.campo === campo && s.ordem === "asc" ? "desc" : "asc" }));
    setPage(1);
  };
  const toggleSel = (id: string) => setSel((s) => { const n = new Set(s); if (!n.delete(id)) n.add(id); return n; });
  const todosMarcados = itens.length > 0 && itens.every((i) => sel.has(i.id));
  const setFiltro = (patch: Partial<Filtros>) => (setF((x) => ({ ...x, ...patch })), setPage(1));
  // «todas as lojas» (escolha da vista do celular) é o que esta lista já mostra sem loja: não conta como filtro
  const algumFiltro = Object.entries(f).some(([k, v]) => v && k !== "fornecedor_nome" && v !== "todas");
  const marca = (extras.data ?? []).find((c) => /marca/i.test(c.nome));
  // Modelo tem chip próprio; os demais campos extras do produto ficam juntos num só. Os dois gravam em `campos_extras` (JSON campo → texto).
  const modelo = produto ? (extras.data ?? []).find((c) => c !== marca && /modelo/i.test(c.nome)) : undefined;
  const outros = produto ? (extras.data ?? []).filter((c) => c !== marca && c !== modelo) : [];
  const porCampo: Record<string, string> = lerCamposExtrasFiltro(f.campos_extras);
  const filtrarCampos = (patch: Record<string, string>) => {
    const preenchidos = Object.entries({ ...porCampo, ...patch }).filter(([, v]) => v);
    setFiltro({ campos_extras: preenchidos.length ? JSON.stringify(Object.fromEntries(preenchidos)) : "" });
  };
  const usados = outros.filter((c) => porCampo[c.id]);

  // no celular o lote vira a barra do ListaCartoes, com este menu (o computador e o tablet seguem com a barra `.bulk`)
  const menuLote = (close: () => void) => (
    <MenuMassa
      {...propsMassa}
      fechar={close}
      extrasEditar={
        <>
          {produto && (
            <div className="menu-rolagem" style={{ maxHeight: 300, overflow: "auto" }}>
              <div className="h">Alterar grupo</div>
              <button className="it" onClick={() => (close(), massa.mutate({ acao: "trocar_grupo" }))}>Sem grupo</button>
              {(grupos.data ?? []).map((g) => (
                <button key={g.id} className="it" onClick={() => (close(), massa.mutate({ acao: "trocar_grupo", grupo_id: g.id }))}>{nomeGrupo(g)}</button>
              ))}
            </div>
          )}
          {produto && <button className="it" onClick={() => (close(), setAjusteProdutos(true))}><SlidersHorizontal className="ic" />Ajustar produtos</button>}
          {produto && <MenuTagsLote ids={[...sel]} fechar={close} aoFeito={() => setSel(new Set())} />}
        </>
      }
      extras={produto && <button className="it" onClick={() => (close(), nav({ to: "/itens/etiquetas", search: { ids: [...sel].join(",") } as never }))}><Printer className="ic" />Etiquetas</button>}
    />
  );

  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Cadastros</div>
          <h1>{cfg.titulo}</h1>
        </div>
        <div className="actions">
          <Popover
            align="right"
            trigger={gatilhoMais({ rotulo: "Mais" })}
          >
            {(close) => (
              <>
                {can(`${cfg.perm}.importar`) && (
                  <Link to={`/itens/${rota}/importar`} className="it" onClick={close}>
                    <UploadSimple className="ic" />
                    Importar planilha
                  </Link>
                )}
                {produto && can("fiscal.notas.criar") && (
                  <Link to="/fiscal/importar-xml" search={{ cadastrar: "produtos" } as never} className="it" onClick={close}>
                    <FileCode className="ic" />
                    Importar de notas fiscais (XML)
                  </Link>
                )}
                {can(`${cfg.perm}.exportar`) && (
                  <ItensExportar close={close} exportar={exportar} baixando={baixando} />
                )}
                {produto && (
                  <button className="it" onClick={() => (close(), setCatalogo(true))}>
                    <BookOpenText className="ic" />
                    Catálogo para o cliente
                  </button>
                )}
                {produto && can("itens.produtos.editar") && (
                  <>
                    <div className="sep" />
                    <button className="it" onClick={() => (close(), setAjuste(true))}>
                      <CurrencyCircleDollar className="ic" />
                      Ajustar preços em massa
                    </button>
                    <button className="it" disabled={!sel.size} title={sel.size ? undefined : "Marque os produtos na lista"} onClick={() => (close(), setAjusteProdutos(true))}>
                      <SlidersHorizontal className="ic" />
                      Ajustar produtos em massa
                    </button>
                    <Link to="/itens/reajuste-precos" className="it" onClick={close}>
                      <CurrencyCircleDollar className="ic" />
                      Reajustar preços
                    </Link>
                  </>
                )}
              </>
            )}
          </Popover>
          {produto && (
            <Link to="/itens/etiquetas" className="btn">
              <Printer className="ic" />
              Etiquetas
            </Link>
          )}
          {can(`${cfg.perm}.criar`) && (
            <Link to={`/itens/${rota}/novo`} className="btn primary" data-testid="novo">
              <Plus className="ic" />
              Novo {cfg.nome} <span className="kbd">N</span>
            </Link>
          )}
        </div>
      </div>

      <ItensTabs />

      {produto && (
        <div className="quick reveal" role="group" aria-label="Situação do estoque">
          {[
            { v: "", l: "Todos", n: resumo.data?.total },
            { v: "zerado", l: "Sem estoque", n: resumo.data?.zerado, c: "var(--danger)" },
            { v: "abaixo_minimo", l: "Abaixo do mínimo", n: resumo.data?.abaixo_minimo, c: "var(--warning)" },
            { v: "acima_maximo", l: "Acima do máximo", n: resumo.data?.acima_maximo, c: "var(--info)" },
            { v: "negativo", l: "Negativo", n: resumo.data?.negativo, c: "var(--danger)" },
          ].map((s) => (
            <button key={s.v} className={`q ${f.situacao_estoque === s.v && !(s.v === "" && f.ativo === "false") ? "on" : ""}`} onClick={() => setFiltro({ situacao_estoque: s.v, ativo: s.v === "" ? "" : f.ativo })}>
              {s.c && <i className="dot" style={{ background: s.c }} />}
              {s.l} <b className="num">{s.n ?? "–"}</b>
            </button>
          ))}
          <button className={`q ${f.ativo === "false" ? "on" : ""}`} onClick={() => setFiltro({ ativo: f.ativo === "false" ? "" : "false", situacao_estoque: "" })}>
            <i className="dot" style={{ background: "var(--text-3)" }} />
            Inativos <b className="num">{resumo.data?.inativos ?? "–"}</b>
          </button>
        </div>
      )}

      <div className="toolbar reveal">
        <CampoBusca
          ref={busca} valor={q} aoMudar={setQ} rotulo="Buscar" data-testid="busca-lista" placeholder={produto ? "Nome, código ou código de barras (leitor)" : "Nome ou código"} limpar atalho="/"
          sugestoes={{
            buscar: async (t, signal) => (await api.call(api.client.GET(`/${rota}` as "/produtos", { params: { query: { ...query, sort: undefined, order: undefined, q: t, page: 1, per_page: MAX_SUGESTOES } as never }, signal }))).items ?? [],
            linha: (p) => ({
              titulo: p.nome,
              detalhe: [p.codigo, p.grupo_nome].filter(Boolean).join(" · "),
              foto: produto ? p.foto_id ?? null : undefined,
              colunas: [produto && { titulo: "Preço", valor: brl(p.valor_venda) }],
            }),
            abrir: (p) => setAberto(p.id),
          }}
        />
        {(lojas.data ?? []).length > 1 && <ChipFiltro rotulo="Loja" valor={f.loja_id === "todas" ? "" : f.loja_id} opcoes={(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))} aoEscolher={(v) => setFiltro({ loja_id: v })} alturaMax={320} comTitulo ausente="…" />}
        {produto && <ChipFiltro rotulo="Grupo" valor={f.grupo_id} opcoes={(grupos.data ?? []).map((g) => ({ value: g.id, label: nomeGrupo(g) }))} aoEscolher={(v) => setFiltro({ grupo_id: v })} alturaMax={320} comTitulo ausente="…" />}
        {produto && (tagsProduto.data?.items ?? []).length > 0 && <ChipFiltro rotulo="Tag" valor={f.tag_id} opcoes={(tagsProduto.data?.items ?? []).map((t) => ({ value: t.id, label: t.nome }))} aoEscolher={(v) => setFiltro({ tag_id: v })} alturaMax={320} comTitulo ausente="…" />}
        <ChipFiltro rotulo="Ativo" valor={f.ativo} opcoes={[{ value: "true", label: "Ativos" }, { value: "false", label: "Inativos" }]} aoEscolher={(v) => setFiltro({ ativo: v })} alturaMax={320} comTitulo ausente="…" />
        {produto && <FornecedorFiltro valor={f.fornecedor_id} nome={f.fornecedor_nome} aoEscolher={(p) => setFiltro({ fornecedor_id: p.id, fornecedor_nome: p.nome })} aoLimpar={() => setFiltro({ fornecedor_id: "", fornecedor_nome: "" })} />}
        {marca && <ChipCampo campo={marca} valor={f.campo_extra_valor} aoAplicar={(v) => setFiltro({ campo_extra_id: v ? marca.id : "", campo_extra_valor: v })} />}
        {modelo && <ChipCampo campo={modelo} valor={porCampo[modelo.id] ?? ""} aoAplicar={(v) => filtrarCampos({ [modelo.id]: v })} />}
        {outros.length > 0 && (
          <ChipFiltro rotulo="Campos extras" ativo={usados.length > 0} texto={usados.map((c) => c.nome).join(", ")}>
            {(close) => <FormCamposExtras campos={outros} valores={porCampo} aoAplicar={(v) => (filtrarCampos(v), close())} />}
          </ChipFiltro>
        )}
        {localizar && <ChipTexto rotulo="Localização" valor={f.localizacao} aoAplicar={(v) => setFiltro({ localizacao: v })} />}
        {!produto && (
          <ChipFiltro rotulo="Preço" ativo={!!(f.valor_de || f.valor_ate)} texto={[f.valor_de && `de ${brl(f.valor_de)}`, f.valor_ate && `até ${brl(f.valor_ate)}`].filter(Boolean).join(" ")}>
            {(close) => (
              <form
                style={{ padding: 6, width: 260, display: "grid", gap: 8 }}
                onSubmit={(e) => {
                  e.preventDefault();
                  const dados = new FormData(e.currentTarget);
                  const valor = (campo: string) => {
                    const v = parseNum(String(dados.get(campo) ?? ""));
                    return Number.isFinite(v) ? String(v) : "";
                  };
                  setFiltro({ valor_de: valor("de"), valor_ate: valor("ate") });
                  close();
                }}
              >
                <label style={{ display: "grid", gap: 4 }}>
                  <small className="muted">De (R$)</small>
                  <input name="de" inputMode="decimal" defaultValue={virgula(f.valor_de)} autoFocus />
                </label>
                <label style={{ display: "grid", gap: 4 }}>
                  <small className="muted">Até (R$)</small>
                  <input name="ate" inputMode="decimal" defaultValue={virgula(f.valor_ate)} />
                </label>
                <button className="btn">Filtrar</button>
              </form>
            )}
          </ChipFiltro>
        )}
        {algumFiltro && (
          <button className="chip" onClick={() => (setF(vazio), setQ(""), setPage(1))}>
            <X className="ic" />
            Limpar filtros
          </button>
        )}
        <div className="right">
          {lista.isFetching && <Spinner />}
          <ColunasMenu
            colunas={todas.map((c) => ({ id: c.id, rotulo: c.label }))}
            visiveis={todas.filter((c) => !(ocultas.length ? ocultas : padraoOcultas).includes(c.id)).map((c) => c.id)}
            aoAlternar={(id, marcada) => {
              const lista = ocultas.length ? ocultas : padraoOcultas;
              setOcultas(marcada ? lista.filter((i) => i !== id) : [...lista, id]);
            }}
            aoRestaurar={() => setOcultas([])}
            fixas={[{ id: "nome", rotulo: "Nome" }]}
            cabecalho="Colunas visíveis"
            variante="icone"
            title="Colunas"
          />
        </div>
      </div>

      <ErroApoio consultas={[[lojas, OQUE.lojas], ...(produto ? [[grupos, OQUE.grupos] as const] : []), [tabelas, OQUE.tabelas], [extras, OQUE.extras]]} />
      <AvisoAtualizar q={lista} />
      <TabelaResponsiva rotulo={cfg.titulo}
        className="table-wrap reveal"
        semCartoes={lista.isLoading || itens.length === 0}
        reiniciar={JSON.stringify(query)}
        lote={{ quantidade: sel.size, limpar: () => setSel(new Set()), acoes: <Popover align="right" trigger={gatilhoMais({ rotulo: "Ações", testid: "lote-acoes", classe: "btn" })}>{menuLote}</Popover> }}
        colunas={[
          { id: "selecao", label: "Seleção", prioridade: 1, papel: "selecao" },
          { id: "nome", label: produto ? "Produto" : "Serviço", prioridade: 1 },
          ...colunas.map((c) => ({ id: c.id, label: c.label, prioridade: (["valor", "estoque"].includes(c.id) || c.id === primeiraTabela ? 1 : ["codigo", "custo", "barras", "grupo", "localizacao", "criado_em"].includes(c.id) ? 2 : 3) as 1 | 2 | 3 })),
          { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
        ] satisfies ColunaResponsiva[]}
      >
        <table>
          <thead>
            <tr>
              <th style={{ width: 40 }}>
                <input type="checkbox" aria-label="Selecionar todos" checked={todosMarcados} onChange={() => setSel(todosMarcados ? new Set() : new Set(itens.map((i) => i.id)))} />
              </th>
              <ThOrdenavel ordem={sort.campo === "nome" ? sort.ordem : null} onOrdenar={() => ordenar("nome")}>{produto ? "Produto" : "Serviço"}</ThOrdenavel>
              {colunas.map((c, i) => (
                <ThOrdenavel key={c.id} className={col5Cel(i + 2, c.r ? "r" : "")} ordenavel={!!c.sort} ordem={c.sort && sort.campo === c.sort ? sort.ordem : null} onOrdenar={() => ordenar(c.sort)}>{c.label}</ThOrdenavel>
              ))}
              <ThAcoes style={{ width: 80 }} />
            </tr>
          </thead>
          <tbody>
            {itens.length === 0 && (
              <LinhasDaTabela
                q={lista}
                colunas={colunas.length + 3}
                oque="os itens"
                semLinhas={itens.length === 0}
                vazio={
                  <Empty
                    icon={produto ? <Package className="ic" /> : <Wrench className="ic" />}
                    title={algumFiltro ? "Nenhum resultado com esses filtros" : `Cadastre o primeiro ${cfg.nome}`}
                    text={algumFiltro ? "Tente outra busca ou limpe os filtros." : "Ou importe de uma planilha já utilizada."}
                    action={
                      algumFiltro ? (
                        <button className="btn ghost" onClick={() => (setF(vazio), setQ(""))}>
                          Limpar filtros
                        </button>
                      ) : can(`${cfg.perm}.criar`) ? (
                        <Link to={`/itens/${rota}/novo`} className="btn">
                          <Plus className="ic" />
                          Novo {cfg.nome}
                        </Link>
                      ) : undefined
                    }
                  />
                }
              />
            )}
            {itens.map((p, k) => (
              <tr
                key={p.id}
                style={{ ["--i" as string]: k }}
                className={aberto === p.id ? "sel" : ""}
                {...linhaClicavel(() => setAberto(p.id), { href: `/itens/${rota}/${p.id}` })}
                onDoubleClick={() => nav({ to: `/itens/${rota}/${p.id}` })}
              >
                <td>
                  <input type="checkbox" aria-label={`Selecionar ${p.nome}`} checked={sel.has(p.id)} onChange={() => toggleSel(p.id)} />
                </td>
                <td className="ell" style={{ maxWidth: 380 }}>
                  <div className="prod">
                    {produto && <FotoProduto id={p.foto_id} w={96} className="cp-foto-mini" />}
                    <div className="cell-name" style={{ minWidth: 0 }}>
                      <b className="ell">
                        <LinkLinha href={`/itens/${rota}/${p.id}`} aoAbrir={() => setAberto(p.id)}>{p.nome}</LinkLinha> {!p.ativo && <span className="status s-draft">Inativo</span>}
                      </b>
                      <small>{[p.grupo_nome, p.possui_variacoes ? "com variações" : "", p.unidade_sigla].filter(Boolean).join(" · ") || (produto ? "Sem grupo" : "Serviço")}</small>
                    </div>
                  </div>
                </td>
                {colunas.map((c, i) => (
                  <td key={c.id} className={col5Cel(i + 2, c.r ? "r" : "")}>
                    {c.render(p)}
                  </td>
                ))}
                <td>
                  <div className="row-act">
                    {can(`${cfg.perm}.editar`) && (
                      <Link to={`/itens/${rota}/${p.id}/editar`} className="icon-btn" aria-label="Editar">
                        <PencilSimple className="ic" />
                      </Link>
                    )}
                    <Link to={`/itens/${rota}/${p.id}`} className="icon-btn" aria-label="Abrir ficha">
                      <ArrowSquareOut className="ic" />
                    </Link>
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </TabelaResponsiva>
      <RodapePaginacao
        pagina={page}
        total={total}
        tamanho={perPage}
        paginar={setPage}
        faixa
        nome={cfg.nome}
        plural={cfg.plural}
        botoes="icones"
        numero
        porPagina={{ valor: perPage, mudar: (n) => (setPerPage(n), setPage(1)) }}
      />

      {modo !== "celular" && (
        <BarraMassa
          {...propsMassa}
          onLimpar={() => setSel(new Set())}
          extrasEditar={
            <>
              {produto && (
                <Popover
                  trigger={({ toggle, ref }) => (
                    <button ref={ref} onClick={toggle}>
                      <FolderSimple className="ic" />
                      Alterar grupo
                    </button>
                  )}
                >
                  {(close) => (
                    <div style={{ maxHeight: 300, overflow: "auto" }}>
                      <div className="h">Novo grupo</div>
                      <button className="it" onClick={() => (close(), massa.mutate({ acao: "trocar_grupo" }))}>
                        Sem grupo
                      </button>
                      {(grupos.data ?? []).map((g) => (
                        <button key={g.id} className="it" onClick={() => (close(), massa.mutate({ acao: "trocar_grupo", grupo_id: g.id }))}>
                          {nomeGrupo(g)}
                        </button>
                      ))}
                    </div>
                  )}
                </Popover>
              )}
              {produto && (
                <button onClick={() => setAjusteProdutos(true)}>
                  <SlidersHorizontal className="ic" />
                  Ajustar produtos
                </button>
              )}
              {produto && (
                <Popover
                  trigger={({ toggle, ref }) => (
                    <button ref={ref} onClick={toggle}>
                      <Tag className="ic" />
                      Tags
                    </button>
                  )}
                >
                  {(close) => <MenuTagsLote ids={[...sel]} fechar={close} aoFeito={() => setSel(new Set())} />}
                </Popover>
              )}
            </>
          }
          extras={
            produto && (
              <button onClick={() => nav({ to: "/itens/etiquetas", search: { ids: [...sel].join(",") } as never })}>
                <Printer className="ic" />
                Etiquetas
              </button>
            )
          }
        />
      )}

      <PainelItem rota={rota} id={aberto} onClose={() => setAberto(null)} />
      {produto && <AjustarProdutosModal open={ajusteProdutos} onClose={() => setAjusteProdutos(false)} ids={[...sel]} aoFeito={() => setSel(new Set())} />}
      {produto && <CatalogoModal open={catalogo} onClose={() => setCatalogo(false)} />}
      {produto && <AjustarPrecosModal open={ajuste} onClose={() => setAjuste(false)} ids={sel.size ? [...sel] : undefined} />}
      {confirmNode}
      {exportacaoNode}
    </>
  );
}

function PainelItem({ rota, id, onClose }: { rota: TipoItemRota; id: string | null; onClose: () => void }) {
  const cfg = TIPOS[rota];
  const can = useCan();
  const p = useQuery({ queryKey: [rota, "item", id], enabled: !!id, queryFn: () => api.call(api.client.GET(`/${rota}/{id}` as "/produtos/{id}", { params: { path: { id: id! } } })) });
  const d = p.data;
  return (
    <Drawer open={!!id} onClose={onClose} label={`Resumo do ${cfg.nome}`}>
      <div className="drawer-head">
        <div className="row1">
          <FotoProduto id={d?.fotos?.[0]?.id} w={96} className="cp-foto-mini" />
          <div style={{ minWidth: 0 }}>
            <h2>{d?.nome ?? "…"}</h2>
            <p className="mono">{d?.codigo}</p>
          </div>
          <div className="tools">
            <button className="icon-btn" onClick={onClose} aria-label="Fechar">
              <X className="ic" />
            </button>
          </div>
        </div>
      </div>
      <div className="drawer-body" key={id ?? ""}>
        {erroDoDetalhe(p) ? (
          <ErroCarregar q={p} oque={`o resumo do ${cfg.nome}`} />
        ) : !d ? (
          <div className="sec">
            <Spinner />
          </div>
        ) : (
          <>
            <div className="sec">
              <div className="kpis k2">
                {d.custo_final != null && (
                  <div>
                    <span>Custo final</span>
                    <b className="num">{brl(d.custo_final)}</b>
                  </div>
                )}
                <div>
                  <span>{rota === "produtos" ? "Estoque total" : "Valor de venda"}</span>
                  <b className="num">{rota === "produtos" ? `${qtd(d.estoque_total)} ${d.unidade_sigla}` : brl(d.valor_venda)}</b>
                </div>
              </div>
            </div>
            {rota === "produtos" && d.precos.length > 0 && (
              <div className="sec">
                <h3>Preços</h3>
                <ul className="mini-list">
                  {d.precos.map((t) => (
                    <li key={t.tabela_id} style={{ gridTemplateColumns: t.lucro_pct != null ? "1fr auto auto" : "1fr auto", gap: 12 }}>
                      <span>{t.tabela_nome}</span>
                      {t.lucro_pct != null && <span className="muted num">{virgula(t.lucro_pct)}%</span>}
                      <b className="num">{brl(t.valor)}</b>
                    </li>
                  ))}
                </ul>
              </div>
            )}
            {rota === "produtos" && (
              <div className="sec">
                <h3>Estoque por loja</h3>
                <ul className="mini-list">
                  {d.lojas.map((l) => (
                    <li key={l.loja_id} style={{ gridTemplateColumns: "1fr auto", gap: 12 }}>
                      <span>{l.loja_nome}</span>
                      <span className={`num ${classeEstoque(l.atual ?? "0", l.minimo ?? "0")}`}>
                        {d.possui_variacoes ? "por variação" : qtd(l.atual)} <small className="muted">mín. {qtd(l.minimo)}</small>
                      </span>
                    </li>
                  ))}
                </ul>
              </div>
            )}
            <div className="sec">
              <dl className="kv">
                <dt>Grupo</dt>
                <dd>{d.grupo_nome || "—"}</dd>
                <dt>Cód. barras</dt>
                <dd className="mono">{d.codigo_barras || "SEM GTIN"}</dd>
                <dt>NCM</dt>
                <dd className="mono">{d.ncm || "—"}</dd>
              </dl>
            </div>
          </>
        )}
      </div>
      <div className="drawer-foot">
        {can(`${cfg.perm}.editar`) && (
          <Link to={`/itens/${rota}/${id}/editar`} className="btn">
            <PencilSimple className="ic" />
            Editar
          </Link>
        )}
        <Link to={`/itens/${rota}/${id}`} className="btn primary">
          <ArrowSquareOut className="ic" />
          Abrir ficha
        </Link>
      </div>
    </Drawer>
  );
}
