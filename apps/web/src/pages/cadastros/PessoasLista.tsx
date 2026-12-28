import { usePrefLocal } from "../../lib/prefs-local";
import { RodapePaginacao } from "../../ui/Paginacao";
import { msgErroSimples } from "../../lib/erro";
import { useEtiquetas } from "../marketing/Etiquetas";
import { useRegistrosPorPagina } from "../../lib/gerais";
import { type Schemas } from "@nitrous/api-client";
import {
  ArrowSquareOut,
  Envelope,
  FileCode,
  Funnel,
  GitMerge,
  PencilSimple,
  Plus,
  UploadSimple,
  UserSwitch,
  X,
} from "@phosphor-icons/react";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy, Suspense, useMemo, useRef, useState } from "react";
import { brl, compraSituacaoClass, compraSituacaoLabel, dataBR, digits, iniciais, iniciaisAttrs, situacaoClass, situacaoLabel } from "../../lib/format";
import { enderecoPrincipal, telefoneExibido } from "../../lib/pessoa";
import { OCULTO, oculto } from "../../ui/Protegido";
import { api, useCan } from "../../lib/session";
import { NotaFornecedor } from "../estoque/NotaFornecedor";
import { Drawer, Empty, Field, Input, Popover, Select, Spinner, useConfirm, useToast, ThAcoes, ThOrdenavel } from "../../ui/ui";
import { BarraMassa, MenuMassa, type AcaoMassa } from "../../ui/BarraMassa";
import { gatilhoMais } from "../../ui/GatilhoMais";
import { useExportarLista } from "../../ui/useExportarLista";
import { ItensExportar } from "../../ui/ItensExportar";
import { LinhasDaTabela } from "../../ui/LinhasDaTabela";
import { useReiniciarAoTrocarAntes } from "../../lib/useReiniciarAoTrocar";
import { ChipFiltro } from "../../ui/ChipFiltro";
import { ColunasMenu, alternarNaLista } from "../../ui/ColunasMenu";
import { AvisoAtualizar, ErroCarregar, erroDoDetalhe, ErroOpcoes } from "../../ui/ErroCarregar";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { LinkLinha } from "../../ui/LinkLinha";
import { useModoUI } from "../../shell/modo-ui";
import { TabelaResponsiva, type ColunaResponsiva, col5Cel } from "../../ui/ListaCartoes";
import { CadastrosTabs, PAPEIS, UFS, type TipoPessoaRota } from "./comum";
import { useFuncionariosOpcoes } from "../../lib/listas-apoio";
import { OQUE } from "../../lib/nomes-apoio";
import { useBuscaNoFiltro } from "../../lib/debounce";
import { useAtalhosLista } from "../../lib/atalhos";
import { FiltroCampoExtra, paresCampo, textoExtra, useCamposExtras, type FiltroCampo } from "./FiltroCampoExtra";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";

const DuplicadosMesclar = lazy(() => import("./DuplicadosMesclar").then((m) => ({ default: m.DuplicadosMesclar })));

type Coluna = { id: string; label: string; sort?: string; dica?: string; render: (p: Schemas["PessoaResumo"]) => React.ReactNode; cls?: string };

/** Nota de desempenho por fornecedor (FOR-02): id → nota; ausente = sem dados. `undefined`: sem permissão, a coluna não existe. */
type Notas = Map<string, number | undefined> & { parcial?: boolean };

const ENTIDADE_ROTA = { clientes: "cliente", fornecedores: "fornecedor", transportadoras: "transportadora" } as const;

/** As colunas da lista + uma por campo extra da empresa («Gerenciar colunas» as oferece junto; o id é «x:<campo>»). */
const todasColunas = (rota: TipoPessoaRota, notas?: Notas, extras: Schemas["CampoExtra"][] = []): Coluna[] => [
  ...colunasBase(rota, notas),
  ...extras.map((x): Coluna => ({ id: `x:${x.id}`, label: x.nome, render: (p) => <span className="muted ell">{textoExtra((p.campos_extras ?? {})[x.id])}</span> })),
];

const colunasBase = (rota: TipoPessoaRota, notas?: Notas): Coluna[] =>
  [
    { id: "codigo", label: "Código", sort: "codigo", render: (p: Schemas["PessoaResumo"]) => <span className="mono muted">#{p.codigo}</span> },
    { id: "documento", label: "Documento", sort: "documento", render: (p: Schemas["PessoaResumo"]) => <span className="mono muted">{p.documento_formatado || "—"}</span> },
    { id: "tipo", label: "Tipo", render: (p: Schemas["PessoaResumo"]) => <span className="muted">{{ PF: "Pessoa física", PJ: "Pessoa jurídica", EX: "Estrangeiro" }[p.tipo_pessoa]}</span> },
    ...(rota === "clientes" ? [{ id: "situacao", label: "Situação", render: (p: Schemas["PessoaResumo"]) => (p.situacao ? <span className={`status ${situacaoClass[p.situacao]}`}>{situacaoLabel[p.situacao]}</span> : "—") }] : []),
    ...(rota === "fornecedores" ? [{ id: "compra", label: "Compras", render: (p: Schemas["PessoaResumo"]) => (p.compra_situacao === "liberado" ? <span className="muted">Liberado</span> : <span className={`status ${compraSituacaoClass[p.compra_situacao]}`}>{compraSituacaoLabel[p.compra_situacao]}</span>) }] : []),
    { id: "telefone", label: "Telefone", render: (p: Schemas["PessoaResumo"]) => <span className="num muted">{telefoneExibido(p) || "—"}</span> },
    { id: "celular", label: "Celular", render: (p: Schemas["PessoaResumo"]) => <span className="num muted">{p.celular || "—"}</span> },
    { id: "email", label: "E-mail", render: (p: Schemas["PessoaResumo"]) => <span className="muted ell">{p.email || "—"}</span> },
    { id: "cidade", label: "Cidade/UF", sort: "cidade", render: (p: Schemas["PessoaResumo"]) => <span className="muted">{p.cidade ? `${p.cidade}/${p.uf}` : "—"}</span> },
    ...(rota !== "transportadoras" ? [{ id: "vendedor", label: "Vendedor", render: (p: Schemas["PessoaResumo"]) => <span className="muted">{p.vendedor_nome || "—"}</span> }] : []),
    ...(rota === "fornecedores" && notas ? [{ id: "nota", label: "Nota", sort: "nota", dica: "Nota de desempenho (últimos 12 meses). Ordena só esta página.", render: (p: Schemas["PessoaResumo"]) => <NotaFornecedor nota={notas.get(p.id)} parcial={notas.parcial} /> }] : []),
    { id: "ativo", label: "Ativo", render: (p: Schemas["PessoaResumo"]) => (p.ativo ? <span className="muted">Sim</span> : <span className="status s-draft">Inativo</span>) },
    { id: "criado_em", label: "Cadastrado em", sort: "criado_em", render: (p: Schemas["PessoaResumo"]) => <span className="num muted">{dataBR(p.criado_em)}</span> },
  ] as Coluna[];

const padrao: Record<TipoPessoaRota, string[]> = {
  clientes: ["documento", "situacao", "telefone", "cidade", "vendedor"],
  fornecedores: ["documento", "compra", "telefone", "email", "cidade", "nota"],
  transportadoras: ["documento", "telefone", "cidade"],
};

type Filtros = { q: string; tipo_pessoa: string; ativo: string; vendedor_id: string; situacao: string; venda_situacao: string; codigo: string; email: string; telefone: string; cidade: string; uf: string; bairro: string; etiqueta_id: string; campo: string };
// UX-04: o menu de visões salvas só é baixado com a lista aberta (o bundle inicial tem teto).
const VisoesMenu = lazy(() => import("../../ui/VisoesMenu"));
const vazio: Filtros = { q: "", tipo_pessoa: "", ativo: "", vendedor_id: "", situacao: "", venda_situacao: "", codigo: "", email: "", telefone: "", cidade: "", uf: "", bairro: "", etiqueta_id: "", campo: "" };

export function PessoasLista({ rota }: { rota: TipoPessoaRota }) {
  const cfg = PAPEIS[rota];
  const can = useCan();
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const modo = useModoUI();
  const { confirm, node: confirmNode } = useConfirm();
  const vendedores = useFuncionariosOpcoes();
  const busca = useRef<HTMLInputElement>(null);

  const [f, setF] = useState<Filtros>(vazio);
  const [q, setQ] = useState("");
  const [adv, setAdv] = useState(false);
  const [duplicados, setDuplicados] = useState(false);
  const etiquetas = useEtiquetas(rota === "clientes" && adv);
  const [advDraft, setAdvDraft] = useState(vazio);
  const [sort, setSort] = useState({ campo: "nome", ordem: "asc" as "asc" | "desc" });
  const [page, setPage] = useState(1);
  const tamanhoPadrao = useRegistrosPorPagina();
  const [escolha, setPerPage] = useState(0);
  const perPage = escolha || tamanhoPadrao;
  const [sel, setSel] = useState<Set<string>>(new Set());
  const [aberto, setAberto] = useState<string | null>(null);
  const chaveCols = `nitrous:colunas:${rota}`;
  // colunas pessoais (guardadas no aparelho); as de uma visão salva ficam à parte e não as sobrescrevem
  const [colsPessoais, setColsPessoais] = usePrefLocal<string[]>(chaveCols, padrao[rota], (v): v is string[] => Array.isArray(v));
  const [colsVisao, setColsVisao] = useState<string[] | null>(null);
  const cols = colsVisao ?? colsPessoais;
  const setCols = (v: string[] | ((x: string[]) => string[])) => (colsVisao ? setColsVisao(typeof v === "function" ? v(colsVisao) : v) : setColsPessoais(v));

  // reinicia quando troca de cadastro. Antes dos efeitos do menu de visões, que aplica a visão padrão depois
  // (sem isso o reinício apagava a visão padrão recém-aplicada)
  useReiniciarAoTrocarAntes(rota, () => {
    setF(vazio);
    setQ("");
    setPage(1);
    setSel(new Set());
    setAberto(null);
    setColsVisao(null);
  });

  // o filtro de texto e a página seguem a busca atrasada
  useBuscaNoFiltro(q, setF, setPage);

  useAtalhosLista({ busca, novo: can(`${cfg.perm}.criar`) ? () => nav({ to: `/cadastros/${rota}/novo` }) : undefined });

  const query = useMemo(() => {
    // a nota (FOR-02) é calculada, não é coluna do cadastro: ordena só a página, no navegador
    const o: Record<string, string | number> = { page, per_page: perPage, sort: sort.campo === "nota" ? "nome" : sort.campo, order: sort.campo === "nota" ? "asc" : sort.ordem };
    for (const [k, v] of Object.entries(f)) if (v) o[k] = v;
    return o;
  }, [f, page, perPage, sort]);

  const lista = useQuery({
    queryKey: [rota, "lista", query],
    queryFn: () => api.call(api.client.GET(`/${rota}` as "/clientes", { params: { query: query as never } })),
    placeholderData: keepPreviousData,
  });
  // erro-silencioso: só os números dos atalhos de situação financeira; sem eles os atalhos mostram «–», filtram igual e a lista tem o erro próprio
  const resumo = useQuery({ queryKey: [rota, "resumo"], enabled: rota === "clientes", queryFn: () => api.call(api.client.GET("/clientes/resumo")) });

  const verNota = rota === "fornecedores" && can("estoque.compras.ver");
  // só os fornecedores da página: a nota é calculada para o que está na tela
  const idsPagina = (lista.data?.items ?? []).map((i) => i.id);
  const desempenho = useQuery({
    queryKey: ["desempenho-fornecedores", 12, idsPagina],
    enabled: verNota && idsPagina.length > 0,
    staleTime: 60_000,
    placeholderData: keepPreviousData,
    queryFn: () => api.call(api.client.GET("/desempenho-fornecedores", { params: { query: { meses: 12, fornecedor_id: idsPagina } } })),
  });
  const notas = useMemo<Notas | undefined>(
    () => (verNota ? Object.assign(new Map((desempenho.data?.items ?? []).map((d) => [d.fornecedor_id, d.nota])), { parcial: !!desempenho.data?.visao_parcial }) : undefined),
    [verNota, desempenho.data],
  );
  // erro-silencioso: só as colunas e o filtro dos campos extras; sem a definição a lista continua com as colunas padrão
  const extrasDefs = useCamposExtras(ENTIDADE_ROTA[rota]).data;
  const colunas = todasColunas(rota, notas, extrasDefs).filter((c) => cols.includes(c.id));
  const itens = useMemo(() => {
    const base = lista.data?.items ?? [];
    if (sort.campo !== "nota" || !notas) return base;
    const sinal = sort.ordem === "asc" ? 1 : -1;
    // sem nota fica sempre no fim, em qualquer sentido
    return [...base].sort((a, b) => {
      const x = notas.get(a.id), y = notas.get(b.id);
      if (x === undefined || y === undefined) return x === y ? 0 : x === undefined ? 1 : -1;
      return (x - y) * sinal;
    });
  }, [lista.data?.items, sort, notas]);
  const total = lista.data?.total ?? 0;

  const massa = useMutation({
    mutationFn: (body: { acao: "ativar" | "inativar" | "excluir" | "trocar_vendedor"; vendedor_id?: string }) =>
      api.call(api.client.POST(`/${rota}/acoes-em-massa` as "/clientes/acoes-em-massa", { body: { ids: [...sel], ...body } })),
    onSuccess: (r, v) => {
      toast(`${r.afetados} ${r.afetados === 1 ? cfg.nome : cfg.plural} ${{ ativar: "ativados", inativar: "inativados", excluir: "excluídos", trocar_vendedor: "com novo vendedor" }[v.acao]}`);
      setSel(new Set());
      qc.invalidateQueries({ queryKey: [rota] });
      qc.invalidateQueries({ queryKey: ["total"] });
    },
    onError: (e) => toast(msgErroSimples(e, "Não foi possível concluir."), "erro"),
  });

  const { exportar, baixar, baixando, node: exportacaoNode } = useExportarLista({ rota, sort, f });
  const exportarEmails = () => baixar(`/clientes/exportar-emails`, { sucesso: "E-mails exportados", falha: "Não foi possível exportar." }, { pedir: "/clientes/exportar-emails/aprovacao" });

  const ordenar = (campo?: string) => {
    if (!campo) return;
    setSort((s) => ({ campo, ordem: s.campo === campo && s.ordem === "asc" ? "desc" : "asc" }));
    setPage(1);
  };
  const toggleSel = (id: string) => setSel((s) => { const n = new Set(s); if (!n.delete(id)) n.add(id); return n; });
  const todosMarcados = itens.length > 0 && itens.every((i) => sel.has(i.id));
  const setFiltro = (k: keyof Filtros, v: string) => {
    setF((x) => ({ ...x, [k]: v }));
    setPage(1);
  };
  const campoDraft = (v: string): FiltroCampo | null => { const [id, ...r] = v.split(":"); return id ? { id, valor: r.join(":") } : null; };
  // visões salvas: filtros (em texto), colunas e ordem; sem visão escolhida nada muda
  const captarVisao = () => ({
    filtros: Object.fromEntries(Object.entries({ ...f, q }).filter(([, v]) => v)),
    colunas: cols,
    ordem: { campo: sort.campo, sentido: sort.ordem },
  });
  const aplicarVisao = (v: { filtros: Record<string, string>; colunas: string[]; ordem?: { campo: string; sentido: "asc" | "desc" } } | null) => {
    const g = v?.filtros ?? {};
    setQ(g.q ?? "");
    setF({ ...vazio, ...Object.fromEntries(Object.keys(vazio).map((k) => [k, g[k] ?? ""])) });
    const validas = (v?.colunas ?? []).filter((c) => todasColunas(rota).some((x) => x.id === c));
    setColsVisao(validas.length ? validas : null);
    setSort(v?.ordem ? { campo: v.ordem.campo, ordem: v.ordem.sentido } : { campo: "nome", ordem: "asc" });
    setPage(1);
  };
  const filtrosAtivos = (["codigo", "email", "telefone", "cidade", "uf", "bairro", "etiqueta_id", "campo"] as const).filter((k) => f[k]).length;

  // o que a barra `.bulk` e o menu do celular têm em comum
  const propsMassa = {
    quantidade: sel.size,
    podeEditar: can(`${cfg.perm}.editar`),
    podeExcluir: can(`${cfg.perm}.excluir`),
    onAcao: (acao: AcaoMassa) => massa.mutate({ acao }),
    confirm,
    confirmarExclusao: { nome: cfg.nome, plural: cfg.plural, detalhe: "Eles deixam de aparecer nas listas e buscas. O histórico é mantido." },
  };

  // no celular o lote vira a barra do ListaCartoes, com este menu (o computador e o tablet seguem com a barra `.bulk`)
  const menuLote = (close: () => void) => (
    <MenuMassa
      {...propsMassa}
      fechar={close}
      extrasEditar={
        rota !== "transportadoras" && (
          <>
            <div className="h">Alterar vendedor</div>
            {(vendedores.data ?? []).map((v) => (
              <button key={v.value} className="it" onClick={() => (close(), massa.mutate({ acao: "trocar_vendedor", vendedor_id: v.value }))}>{v.label}</button>
            ))}
          </>
        )
      }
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
                {can(`${cfg.perm}.exportar`) && (
                  <ItensExportar close={close} exportar={exportar} baixando={baixando} />
                )}
                {rota === "clientes" && can("cadastros.clientes.exportar") && (
                  <button className="it" onClick={() => (close(), exportarEmails())} aria-disabled={baixando || undefined}>
                    <Envelope className="ic" />
                    Exportar e-mails
                  </button>
                )}
                {can("fiscal.notas.criar") && (
                  <Link to="/fiscal/importar-xml" search={{ cadastrar: rota } as never} className="it" onClick={close}>
                    <FileCode className="ic" />
                    Importar de notas fiscais (XML)
                  </Link>
                )}
                {can("cadastros.mesclar") && can(`${cfg.perm}.editar`) && (
                  <button className="it" onClick={() => (close(), setDuplicados(true))} data-testid="possiveis-duplicados">
                    <GitMerge className="ic" />
                    Possíveis duplicados
                  </button>
                )}
                {can("cadastros.auxiliares.ver") && (
                  <>
                    <div className="sep" />
                    <Link to="/cadastros/auxiliares" className="it" onClick={close}>
                      Campos extras e tipos
                    </Link>
                  </>
                )}
              </>
            )}
          </Popover>
          {rota !== "transportadoras" && can(`${cfg.perm}.importar`) && (
            <Link to={`/cadastros/${rota}/importar`} className="btn">
              <UploadSimple className="ic" />
              Importar
            </Link>
          )}
          {can(`${cfg.perm}.criar`) && (
            <Link to={`/cadastros/${rota}/novo`} className="btn primary" data-testid="novo">
              <Plus className="ic" />
              Novo {cfg.nome} <span className="kbd">N</span>
            </Link>
          )}
        </div>
      </div>

      <CadastrosTabs />

      {rota === "clientes" && (
        <div className="quick reveal" role="group" aria-label="Situação financeira">
          {[
            { v: "", l: "Todos", n: resumo.data?.total },
            { v: "novo", l: "Novos", n: resumo.data?.novo, c: "var(--text-3)" },
            { v: "em_dia", l: "Em dia", n: resumo.data?.em_dia, c: "var(--success)" },
            { v: "a_vencer", l: "A vencer", n: resumo.data?.a_vencer, c: "var(--warning)" },
            { v: "atrasado", l: "Atrasados", n: resumo.data?.atrasado, c: "var(--danger)" },
          ].map((s) => (
            <button key={s.v} className={`q ${f.situacao === s.v ? "on" : ""}`} onClick={() => setFiltro("situacao", s.v)}>
              {s.c && <i className="dot" style={{ background: s.c }} />}
              {s.l} <b className="num">{s.n ?? "–"}</b>
            </button>
          ))}
        </div>
      )}

      {rota !== "transportadoras" && <ErroOpcoes q={vendedores} oque={OQUE.vendedores} />}
      <div className="toolbar reveal">
        <CampoBusca
          ref={busca} valor={q} aoMudar={setQ} rotulo="Buscar" data-testid="busca-lista" placeholder="Nome, fantasia, CPF/CNPJ, telefone ou e-mail" limpar atalho="/"
          sugestoes={{
            // sem `sort`: o servidor ordena pela proximidade do texto (exato, começa, contém, semelhante)
            buscar: async (t, signal) => (await api.call(api.client.GET(`/${rota}` as "/clientes", { params: { query: { ...query, sort: undefined, order: undefined, q: t, page: 1, per_page: MAX_SUGESTOES } as never }, signal }))).items ?? [],
            linha: (p) => ({ titulo: p.nome, detalhe: [p.documento_formatado, p.razao_social, p.cidade && `${p.cidade}/${p.uf}`].filter(Boolean).join(" · ") }),
            abrir: (p) => setAberto(p.id),
          }}
        />
        <ChipFiltro rotulo="Tipo" valor={f.tipo_pessoa} opcoes={[{ value: "PF", label: "Pessoa física" }, { value: "PJ", label: "Pessoa jurídica" }, { value: "EX", label: "Estrangeiro" }]} aoEscolher={(v) => setFiltro("tipo_pessoa", v)} comTitulo />
        <ChipFiltro rotulo="Ativo" valor={f.ativo} opcoes={[{ value: "true", label: "Ativos" }, { value: "false", label: "Inativos" }]} aoEscolher={(v) => setFiltro("ativo", v)} comTitulo />
        {rota === "clientes" && <ChipFiltro rotulo="Situação de venda" valor={f.venda_situacao} opcoes={[{ value: "liberado", label: "Liberado" }, { value: "em_espera", label: "Em espera" }, { value: "bloqueado", label: "Bloqueado" }]} aoEscolher={(v) => setFiltro("venda_situacao", v)} comTitulo />}
        {rota !== "transportadoras" && <ChipFiltro rotulo="Vendedor" valor={f.vendedor_id} opcoes={vendedores.data ?? []} aoEscolher={(v) => setFiltro("vendedor_id", v)} comTitulo />}
        <button className={`chip ${adv || filtrosAtivos ? "on" : ""}`} onClick={() => (setAdvDraft(f), setAdv((a) => !a))} aria-expanded={adv}>
          <Funnel className="ic" />
          Mais filtros{filtrosAtivos ? <b> {filtrosAtivos}</b> : null}
        </button>
        {rota !== "transportadoras" && (
          <Suspense fallback={null}>
            <VisoesMenu key={rota} tela={rota} captar={captarVisao} aplicar={aplicarVisao} />
          </Suspense>
        )}
        <div className="right">
          {lista.isFetching && <Spinner />}
          <ColunasMenu
            colunas={todasColunas(rota, notas, extrasDefs).map((c) => ({ id: c.id, rotulo: c.label }))}
            visiveis={cols}
            aoAlternar={(id, marcada) => setCols((x) => alternarNaLista(x, id, marcada))}
            aoRestaurar={() => setCols(padrao[rota])}
            fixas={[{ id: "nome", rotulo: "Nome" }]}
            cabecalho="Colunas visíveis"
            variante="icone"
            title="Colunas"
          />
        </div>
      </div>

      <div className={`adv ${adv ? "open" : ""}`}>
        <div className="adv-inner">
          <form
            onSubmit={(e) => {
              e.preventDefault();
              setF({ ...advDraft, q: f.q, tipo_pessoa: f.tipo_pessoa, ativo: f.ativo, vendedor_id: f.vendedor_id, situacao: f.situacao, venda_situacao: f.venda_situacao });
              setPage(1);
              setAdv(false);
            }}
          >
            <div className="fgrid g4">
              <Field label="Código">
                <Input inputMode="numeric" value={advDraft.codigo} onChange={(e) => setAdvDraft({ ...advDraft, codigo: digits(e.target.value) })} />
              </Field>
              <Field label="E-mail">
                <Input inputMode="email" value={advDraft.email} onChange={(e) => setAdvDraft({ ...advDraft, email: e.target.value })} />
              </Field>
              <Field label="Telefone/celular">
                <Input inputMode="tel" value={advDraft.telefone} onChange={(e) => setAdvDraft({ ...advDraft, telefone: e.target.value })} />
              </Field>
              <Field label="Bairro">
                <Input value={advDraft.bairro} onChange={(e) => setAdvDraft({ ...advDraft, bairro: e.target.value })} />
              </Field>
              <Field label="Cidade" span={2}>
                <Input value={advDraft.cidade} onChange={(e) => setAdvDraft({ ...advDraft, cidade: e.target.value })} />
              </Field>
              <Field label="UF">
                <Select value={advDraft.uf} onChange={(e) => setAdvDraft({ ...advDraft, uf: e.target.value })} placeholder="Todas" options={UFS.map((u) => ({ value: u, label: u }))} />
              </Field>
              {rota === "clientes" && <Field label="Etiqueta">
                <Select value={advDraft.etiqueta_id} onChange={(e) => setAdvDraft({ ...advDraft, etiqueta_id: e.target.value })} placeholder="Todas"
                  options={(etiquetas.data?.items ?? []).map((item) => ({ value: item.id, label: item.nome }))} />
              </Field>}
              <FiltroCampoExtra entidade={ENTIDADE_ROTA[rota]} ligado={adv} valor={campoDraft(advDraft.campo)} onChange={(c) => setAdvDraft({ ...advDraft, campo: paresCampo(c)?.[0] ?? (c ? `${c.id}:` : "") })} />
            </div>
            <div className="adv-foot">
              <button type="button" className="btn ghost" onClick={() => (setAdvDraft(vazio), setF((x) => ({ ...vazio, q: x.q })), setPage(1))}>
                Limpar
              </button>
              <button className="btn">Aplicar filtros</button>
            </div>
          </form>
        </div>
      </div>

      <AvisoAtualizar q={lista} />
      {/* UX-25: sem isto a coluna «Nota» mostrava «Sem dados» em todos, como se nenhum fornecedor tivesse compras avaliadas */}
      {colunas.some((c) => c.id === "nota") && <ErroOpcoes q={desempenho} oque="as notas de desempenho dos fornecedores" />}
      <TabelaResponsiva rotulo={cfg.titulo}
        className="table-wrap reveal"
        semCartoes={lista.isLoading || itens.length === 0}
        reiniciar={JSON.stringify(query)}
        lote={{ quantidade: sel.size, limpar: () => setSel(new Set()), acoes: <Popover align="right" trigger={gatilhoMais({ rotulo: "Ações", testid: "lote-acoes", classe: "btn" })}>{menuLote}</Popover> }}
        colunas={[
          { id: "selecao", label: "Seleção", prioridade: 1, papel: "selecao" },
          { id: "nome", label: "Nome", prioridade: 1 },
          ...colunas.map((c, i) => ({ id: c.id, label: c.label, prioridade: (padrao[rota].includes(c.id) ? (i < 2 ? 1 : i < 4 ? 2 : 3) : 2) as 1 | 2 | 3 })),
          { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
        ] satisfies ColunaResponsiva[]}
      >
        <table>
          <thead>
            <tr>
              <th style={{ width: 40 }}>
                <input type="checkbox" aria-label="Selecionar todos" checked={todosMarcados} onChange={() => setSel(todosMarcados ? new Set() : new Set(itens.map((i) => i.id)))} />
              </th>
              <ThOrdenavel ordem={sort.campo === "nome" ? sort.ordem : null} onOrdenar={() => ordenar("nome")}>Nome</ThOrdenavel>
              {colunas.map((c, i) => (
                <ThOrdenavel key={c.id} className={col5Cel(i + 2)} title={c.dica} ordenavel={!!c.sort} ordem={c.sort && sort.campo === c.sort ? sort.ordem : null} onOrdenar={() => ordenar(c.sort)}>{c.label}</ThOrdenavel>
              ))}
              <ThAcoes style={{ width: 80 }} />
            </tr>
          </thead>
          <tbody>
            {itens.length === 0 && (
              <LinhasDaTabela
                q={lista}
                colunas={colunas.length + 3}
                oque="o cadastro"
                semLinhas={itens.length === 0}
                vazio={
                  <Empty
                    title={f.q || Object.values(f).some(Boolean) ? "Nenhum resultado com esses filtros" : `Cadastre ${cfg.artigo} primeir${cfg.artigo} ${cfg.nome}`}
                    text={f.q || Object.values(f).some(Boolean) ? "Tente outra busca ou limpe os filtros." : rota === "transportadoras" ? undefined : "Ou importe de uma planilha já utilizada."}
                    action={
                      Object.values(f).some(Boolean) ? (
                        <button className="btn ghost" onClick={() => (setF(vazio), setQ(""))}>
                          Limpar filtros
                        </button>
                      ) : can(`${cfg.perm}.criar`) ? (
                        <Link to={`/cadastros/${rota}/novo`} className="btn">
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
                {...linhaClicavel(() => setAberto(p.id), { href: `/cadastros/${rota}/${p.id}` })}
                onDoubleClick={(e) => {
                  if (modo !== "desktop" && (e.target as HTMLElement).closest("input, button, a, label, select, textarea, [role=button]")) return;
                  nav({ to: `/cadastros/${rota}/${p.id}` });
                }}
              >
                <td>
                  <input type="checkbox" aria-label={`Selecionar ${p.nome}`} checked={sel.has(p.id)} onChange={() => toggleSel(p.id)} />
                </td>
                <td className="cell-name ell" style={{ maxWidth: 340 }}>
                  <div {...iniciaisAttrs(p.nome)}>
                    <b><LinkLinha href={`/cadastros/${rota}/${p.id}`} aoAbrir={() => setAberto(p.id)}>{p.nome}</LinkLinha></b>
                    <small>{p.tipo_pessoa === "PJ" ? p.razao_social || "Pessoa jurídica" : p.tipo_pessoa === "PF" ? "Pessoa física" : "Estrangeiro"}</small>
                  </div>
                </td>
                {colunas.map((c, i) => (
                  <td key={c.id} className={col5Cel(i + 2)}>{c.render(p)}</td>
                ))}
                <td>
                  <div className="row-act">
                    {can(`${cfg.perm}.editar`) && (
                      <Link to={`/cadastros/${rota}/${p.id}/editar`} className="icon-btn" aria-label="Editar">
                        <PencilSimple className="ic" />
                      </Link>
                    )}
                    <Link to={`/cadastros/${rota}/${p.id}`} className="icon-btn" aria-label="Abrir ficha">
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
            rota !== "transportadoras" && (
              <Popover
                trigger={({ toggle, ref }) => (
                  <button ref={ref} onClick={toggle}>
                    <UserSwitch className="ic" />
                    Alterar vendedor
                  </button>
                )}
              >
                {(close) => (
                  <>
                    <div className="h">Novo vendedor</div>
                    {(vendedores.data ?? []).map((v) => (
                      <button key={v.value} className="it" onClick={() => (close(), massa.mutate({ acao: "trocar_vendedor", vendedor_id: v.value }))}>
                        {v.label}
                      </button>
                    ))}
                  </>
                )}
              </Popover>
            )
          }
        />
      )}

      <PainelRapido rota={rota} id={aberto} onClose={() => setAberto(null)} />
      {duplicados && (
        <Suspense fallback={null}>
          <DuplicadosMesclar rota={rota} open={duplicados} onClose={() => setDuplicados(false)} />
        </Suspense>
      )}
      {confirmNode}
      {exportacaoNode}
    </>
  );
}

function PainelRapido({ rota, id, onClose }: { rota: TipoPessoaRota; id: string | null; onClose: () => void }) {
  const cfg = PAPEIS[rota];
  const can = useCan();
  const p = useQuery({ queryKey: [rota, "item", id], enabled: !!id, queryFn: () => api.call(api.client.GET(`/${rota}/{id}` as "/clientes/{id}", { params: { path: { id: id! } } })) });
  const d = p.data;
  const end = enderecoPrincipal(d?.enderecos);
  return (
    <Drawer open={!!id} onClose={onClose} label={`Resumo d${cfg.artigo} ${cfg.nome}`}>
      <div className="drawer-head">
        <div className="row1">
          <div className="big-avatar sm">{d ? iniciais(d.nome) : ""}</div>
          <div style={{ minWidth: 0 }}>
            <h2>{d?.nome ?? "…"}</h2>
            <p className="mono">{d?.documento_formatado || (d ? "Sem documento" : "")}</p>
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
          <ErroCarregar q={p} oque={`o resumo d${cfg.artigo} ${cfg.nome}`} />
        ) : !d ? (
          <div className="sec">
            <Spinner />
          </div>
        ) : (
          <>
            <div className="sec">
              <div className="kpis k2">
                <div>
                  <span>Situação</span>
                  <b>{rota === "clientes" ? (d.situacao ? <span className={`status ${situacaoClass[d.situacao]}`}>{situacaoLabel[d.situacao]}</span> : "—") : d.ativo ? "Ativo" : "Inativo"}</b>
                </div>
                <div>
                  <span>{rota === "clientes" ? "Limite de crédito" : "Código"}</span>
                  <b className="num">{rota === "clientes" ? (oculto(d, "credito") ? OCULTO : d.limite_credito ? brl(d.limite_credito) : "Sem limite") : `#${d.codigo}`}</b>
                </div>
              </div>
            </div>
            <div className="sec">
              <h3>Contato</h3>
              <dl className="kv">
                <dt>Telefone</dt>
                <dd>{telefoneExibido(d) || "—"}</dd>
                <dt>E-mail</dt>
                <dd className="ell">{d.email || "—"}</dd>
                {rota !== "transportadoras" && (
                  <>
                    <dt>Vendedor</dt>
                    <dd>{d.vendedor_nome || "—"}</dd>
                  </>
                )}
                <dt>Endereço</dt>
                <dd>{end ? `${end.logradouro ?? ""}${end.numero ? ", " + end.numero : ""} · ${end.cidade ?? ""}${end.uf ? "/" + end.uf : ""}` : "—"}</dd>
              </dl>
            </div>
            {!!d.contatos?.length && (
              <div className="sec">
                <h3>Outros contatos</h3>
                <ul className="mini-list">
                  {d.contatos.map((c, i) => (
                    <li key={i}>
                      <span className="muted">{c.tipo_nome || "Contato"}</span>
                      <span>{c.nome}</span>
                      <span>{c.valor}</span>
                    </li>
                  ))}
                </ul>
              </div>
            )}
          </>
        )}
      </div>
      <div className="drawer-foot">
        {can(`${cfg.perm}.editar`) && (
          <Link to={`/cadastros/${rota}/${id}/editar`} className="btn">
            <PencilSimple className="ic" />
            Editar
          </Link>
        )}
        <Link to={`/cadastros/${rota}/${id}`} className="btn primary">
          <ArrowSquareOut className="ic" />
          Abrir ficha
        </Link>
      </div>
    </Drawer>
  );
}
