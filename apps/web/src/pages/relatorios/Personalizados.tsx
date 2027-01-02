import { ehSemPermissao, msgErroSimples, msgErroLeitura } from "../../lib/erro";
import { ehProblema, type Schemas } from "@nitrous/api-client";
import { CalendarCheck, ChartBar, DotsThreeVertical, FileXls, Funnel, Lock, MagnifyingGlass, Plus, Printer, Table, UsersThree, X } from "@phosphor-icons/react";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useParams } from "@tanstack/react-router";
import { lazy, Suspense, useEffect, useMemo, useState } from "react";
import { useModoUI } from "../../shell/modo-ui";
import { brl, plural } from "../../lib/format";
import { api, useCan, useLojaDaTela, useMe } from "../../lib/session";
import { Empty, Field, Input, Modal, Motivo, Popover, Select, Spinner, Tabs, useConfirm, useToast } from "../../ui/ui";
import { AvisoAtualizar, ErroCarregar, ErroOpcoes, erroDoDetalhe, estadoDaLista } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { useExportacao } from "../../ui/useExportacao";
import { AgendarEnvio } from "./AgendarEnvio";
import { semRede, SemRede } from "./SemRede";
import "./relatorios.css";
import { numeroAte, virgula } from "../../lib/numeros";
import { fmtDataHoraSeg, fmtDiaISO } from "../../lib/datas";
import { dataIsoValida } from "../../lib/validacao";
import { useFuncionarios } from "../../lib/listas-apoio";
import { BotoesPagina } from "../../ui/Paginacao";
import { radiosTeclado } from "../../ui/useAbasTeclado";
import { SelectBusca } from "../../ui/SelectBusca";

const POR_PAGINA = 100;
const CaixaCelular = lazy(() => import("./celular/CaixaCelular"));
const CascaCelular = lazy(() => import("./celular/CascaCelular"));
const PersonalizadoCelular = lazy(() => import("./celular/PersonalizadoCelular"));

// R-14: relatórios personalizados. O montador escolhe a fonte (um relatório do catálogo), as colunas, os filtros, o
// agrupamento, os meses como colunas e as fórmulas; quem calcula e confere as permissões é a API.
type Def = Schemas["DefPersonalizado"];
type Salvo = Schemas["RelatorioPersonalizado"];
type Fonte = Schemas["FontePersonalizada"];
// meses_omitidos (ROB-126) entra no schema gerado no próximo `pnpm gen:api`; até lá, o `&` o declara (depois é redundante, não quebra).
type Resultado = Schemas["ResultadoPersonalizado"] & { meses_omitidos?: number };
type Formula = Schemas["FormulaPersonalizada"];

const AGREGACOES = [
  { value: "soma", label: "Soma" },
  { value: "media", label: "Média" },
  { value: "contagem", label: "Contagem" },
  { value: "min", label: "Mínimo" },
  { value: "max", label: "Máximo" },
];
const PERIODOS = [
  { value: "mes_atual", label: "Mês atual" },
  { value: "mes_anterior", label: "Mês anterior" },
  { value: "ultimos_30", label: "Últimos 30 dias" },
  { value: "ano_atual", label: "Ano atual" },
  { value: "fixo", label: "Datas fixas" },
];
const ehNum = (t: string) => t === "dinheiro" || t === "numero";
const chaveLista = ["relatorios", "personalizados"] as const;

function useFontes() {
  return useQuery({ queryKey: ["relatorios", "personalizados", "fontes"], queryFn: () => api.call(api.client.GET("/relatorios-personalizados/fontes")), staleTime: 60_000 });
}

const SALVE_ANTES = "Salve as alterações antes de agendar: o envio usa o relatório salvo.";

export function usePersonalizados() {
  return useQuery({ queryKey: chaveLista, queryFn: () => api.call(api.client.GET("/relatorios-personalizados")), staleTime: 30_000 });
}

function resumo(s: Salvo) {
  const d = s.definicao;
  const partes = [`${d.colunas.length} colunas`];
  if (d.pivot) partes.push("meses como colunas");
  else if (d.agrupar?.length) partes.push(`agrupado por ${d.agrupar.length === 1 ? "1 campo" : "2 campos"}`);
  if (d.formulas?.length) partes.push(`${d.formulas.length} fórmula${d.formulas.length > 1 ? "s" : ""}`);
  return partes.join(" · ");
}

/** Cartões dos relatórios salvos (no hub e na lista própria), com o cartão «Novo relatório». */
export function CartoesPersonalizados({ podeCriar }: { podeCriar: boolean }) {
  const celular = useModoUI() === "celular";
  const lista = usePersonalizados();
  const qc = useQueryClient();
  const toast = useToast();
  const nav = useNavigate();
  const { confirm, node } = useConfirm();
  const duplicar = useMutation({
    mutationFn: (id: string) => api.call(api.client.POST("/relatorios-personalizados/{id}/duplicar", { params: { path: { id } } })),
    onSuccess: (r) => {
      qc.invalidateQueries({ queryKey: chaveLista });
      toast("Cópia criada");
      nav({ to: "/relatorios/personalizados/$id", params: { id: r.id } });
    },
    onError: (e) => toast(msgErroSimples(e, "Não foi possível duplicar."), "erro"),
  });
  const excluir = useMutation({
    mutationFn: (id: string) => api.call(api.client.DELETE("/relatorios-personalizados/{id}", { params: { path: { id } } })),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: chaveLista });
      toast("Relatório excluído");
    },
    onError: (e) => toast(msgErroSimples(e, "Não foi possível excluir."), "erro"),
  });
  if (lista.isLoading) return <Spinner />;
  if (semRede(lista)) return <SemRede q={lista} />;
  const itens = lista.data ?? [];
  return (
    <>
      <AvisoAtualizar q={lista} />
      {estadoDaLista(lista, false) === "erro" && <ErroCarregar q={lista} oque={OQUE.personalizados} />}
      <div className="rel-cards" data-testid="personalizados-lista">
        {podeCriar && (
          <Link to="/relatorios/personalizados/novo" className="rel-card novo" data-testid="personalizado-novo">
            <b>
              <span>Novo relatório</span>
              <Plus className="ic" />
            </b>
            <p>Selecione a fonte, os campos, os filtros e o agrupamento.</p>
          </Link>
        )}
        {itens.map((s) => (
          <div key={s.id} className="rel-card salvo" data-testid={`personalizado-${s.id}`}>
            <b>
              <Link to="/relatorios/personalizados/$id" params={{ id: s.id }} className="rel-salvo-nome">
                {s.nome}
              </Link>
              <Popover
                align="right"
                titulo={`Ações de ${s.nome}`}
                trigger={({ toggle, ref, open }) => (
                  <button ref={ref} className="icon-btn" onClick={toggle} aria-expanded={open} aria-label={`Ações de ${s.nome}`} data-testid="personalizado-menu">
                    <DotsThreeVertical className="ic" />
                  </button>
                )}
              >
                {(close) => (
                  <>
                    <button className="it rel-it" onClick={() => (close(), nav({ to: "/relatorios/personalizados/$id", params: { id: s.id } }))}>
                      Abrir
                    </button>
                    {podeCriar && (
                      <button className="it rel-it" onClick={() => (close(), duplicar.mutate(s.id))} data-testid="personalizado-duplicar">
                        Duplicar
                      </button>
                    )}
                    {s.meu && (
                      <button
                        className="it rel-it"
                        onClick={async () => {
                          close();
                          if (await confirm("Excluir o relatório?", `Excluir «${s.nome}»? Os usuários com acesso deixam de vê-lo.`, "Excluir", true, "Cancelar", celular)) excluir.mutate(s.id);
                        }}
                        data-testid="personalizado-excluir"
                      >
                        Excluir
                      </button>
                    )}
                  </>
                )}
              </Popover>
            </b>
            <p>{resumo(s)}</p>
            <span className="meta">
              <span className="tag-src">{s.fonte_titulo}</span>
              {s.visibilidade !== "eu" && (
                <span className="tag-src">
                  <UsersThree className="ic" /> {s.visibilidade === "todos" ? "Todos com acesso" : s.grupos_nomes.join(", ")}
                </span>
              )}
              <span>{s.meu ? "Você" : s.criado_por_nome}</span>
            </span>
          </div>
        ))}
      </div>
      {node}
    </>
  );
}

/** Página «Personalizados»: a lista dos relatórios salvos. */
export function PersonalizadosLista() {
  const can = useCan();
  const podeCriar = can("relatorios.personalizados.editar");
  const nav = useNavigate();
  if (useModoUI() === "celular")
    return (
      <Suspense fallback={<Spinner />}>
        <CascaCelular nome="relatorios-personalizados" titulo="Relatórios personalizados" aoVoltar={() => void nav({ to: "/relatorios" })}>
          <CartoesPersonalizados podeCriar={podeCriar} />
        </CascaCelular>
      </Suspense>
    );
  return (
    <div className="rel-raiz">
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to="/relatorios">Relatórios</Link>
          </div>
          <h1>Relatórios personalizados</h1>
        </div>
        {podeCriar && (
          <div className="actions">
            <Link to="/relatorios/personalizados/novo" className="btn primary">
              <Plus className="ic" /> Novo relatório
            </Link>
          </div>
        )}
      </div>
      <div className="reveal" style={{ marginTop: 18 }}>
        <CartoesPersonalizados podeCriar={podeCriar} />
      </div>
    </div>
  );
}

// ---------- montador ----------

/** Tira da receita o que a permissão de quem abre não deixa ver (as colunas bloqueadas e as fórmulas que dependem delas). */
function podar(def: Def, fonte: Fonte | undefined): Def {
  if (!fonte) return def;
  const bloq = new Set(fonte.colunas.filter((c) => c.bloqueada).map((c) => c.id));
  const escondidas = new Set<string>();
  const formulas: Formula[] = [];
  for (const f of def.formulas ?? []) {
    const refs = [...f.expressao.matchAll(/\[([a-z0-9_]+)\]/g)].map((m) => m[1]);
    if (refs.some((r) => bloq.has(r) || escondidas.has(r))) escondidas.add(f.id);
    else formulas.push(f);
  }
  const pivotOk = def.pivot && !bloq.has(def.pivot.data) && !bloq.has(def.pivot.medida) && !escondidas.has(def.pivot.medida);
  return {
    ...def,
    colunas: def.colunas.filter((c) => !bloq.has(c)),
    agrupar: (def.agrupar ?? []).filter((c) => !bloq.has(c)),
    formulas,
    pivot: pivotOk ? def.pivot : undefined,
  };
}

function receitaPadrao(f: Fonte): Def {
  return { fonte: f.id, colunas: f.colunas.filter((c) => c.padrao).map((c) => c.id), filtros: f.filtros.some((x) => x.id === "loja_id") ? { loja_id: "todas" } : {}, periodo: f.filtros.some((x) => x.id === "de") ? "mes_atual" : "fixo", agrupar: [], agregacoes: {}, formulas: [], total_geral: false, visual: "tabela" };
}

const igual = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

/** Sem conexão antes de o montador abrir: no celular, com o alto da tela para voltar. */
function FalhaDeConexao({ q }: { q: { refetch: () => unknown } }) {
  const celular = useModoUI() === "celular";
  const nav = useNavigate();
  if (!celular) return <SemRede q={q} />;
  return (
    <Suspense fallback={<Spinner />}>
      <CascaCelular nome="relatorio-personalizado" titulo="Relatório personalizado" aoVoltar={() => void nav({ to: "/relatorios/personalizados" })}>
        <SemRede q={q} />
      </CascaCelular>
    </Suspense>
  );
}

export function PersonalizadoTela() {
  const { id } = useParams({ strict: false }) as { id?: string };
  const fontes = useFontes();
  const salvo = useQuery({
    queryKey: ["relatorios", "personalizados", id],
    queryFn: () => api.call(api.client.GET("/relatorios-personalizados/{id}", { params: { path: { id: id! } } })),
    enabled: !!id,
    retry: false,
  });
  if (erroDoDetalhe(fontes)) return <ErroCarregar q={fontes} oque={OQUE.fontes} />;
  if (fontes.isLoading || (id && salvo.isLoading)) return <Spinner />;
  const parada = semRede(fontes) ? fontes : id && semRede(salvo) ? salvo : undefined;
  if (parada) return <FalhaDeConexao q={parada} />;
  // QUAL-40: 404 e 403 seguem em «não encontrado» (o texto já diz «ou você não tem acesso»); rede ou 500 mostram o erro com «Tentar de novo»
  if (id && erroDoDetalhe(salvo) && !ehSemPermissao(salvo.error)) return <ErroCarregar q={salvo} oque="o relatório" />;
  if (id && !salvo.data) {
    return <Empty icon={<MagnifyingGlass className="ic" />} title="Relatório não encontrado" text="Ele não existe, foi excluído ou você não tem acesso a ele." action={<Link to="/relatorios/personalizados" className="btn">Relatórios personalizados</Link>} />;
  }
  return <Montador key={id ?? "novo"} fontes={fontes.data ?? []} salvo={salvo.data} />;
}

function Montador({ fontes, salvo }: { fontes: Fonte[]; salvo?: Salvo }) {
  const toast = useToast();
  const can = useCan();
  const me = useMe();
  const qc = useQueryClient();
  const nav = useNavigate();
  const [fonteId, setFonteId] = useState<string>(salvo?.fonte ?? "");
  const fonte = fontes.find((f) => f.id === fonteId);
  const base = useMemo(() => (salvo && fonte ? podar(salvo.definicao, fonte) : undefined), [salvo, fonte]);
  const [def, setDef] = useState<Def | undefined>(base);
  const [nome, setNome] = useState(salvo?.nome ?? "");
  const [salvando, setSalvando] = useState(false);
  const [vis, setVis] = useState<Salvo["visibilidade"]>(salvo?.visibilidade ?? "eu");
  const [grupos, setGrupos] = useState<string[]>(salvo?.grupos ?? []);
  const [page, setPage] = useState(1);
  const podeEditar = can("relatorios.personalizados.editar");
  const meu = salvo ? salvo.meu : true;
  useEffect(() => {
    if (base && !def) setDef(base);
  }, [base, def]);

  const escolher = (f: Fonte) => {
    setFonteId(f.id);
    setDef(receitaPadrao(f));
  };
  if (!fonte || !def) {
    return <EscolherFonte fontes={fontes} onEscolher={escolher} />;
  }
  return (
    <Tela
      fonte={fonte}
      def={def}
      setDef={(d) => (setDef(d), setPage(1))}
      page={page}
      setPage={setPage}
      salvo={salvo}
      baseSalva={base}
      nome={nome}
      meu={meu}
      podeEditar={podeEditar}
      abrirSalvar={() => setSalvando(true)}
      lojas={me.data?.lojas ?? []}
      onDuplicar={async () => {
        try {
          const r = await api.call(api.client.POST("/relatorios-personalizados/{id}/duplicar", { params: { path: { id: salvo!.id } } }));
          qc.invalidateQueries({ queryKey: chaveLista });
          toast("Cópia criada");
          nav({ to: "/relatorios/personalizados/$id", params: { id: r.id } });
        } catch (e) {
          toast(msgErroSimples(e, "Não foi possível duplicar."), "erro");
        }
      }}
      salvarModal={
        <SalvarModal
          aberto={salvando}
          fechar={() => setSalvando(false)}
          nome={nome}
          setNome={setNome}
          vis={vis}
          setVis={setVis}
          grupos={grupos}
          setGrupos={setGrupos}
          salvo={salvo && meu ? salvo : undefined}
          def={def}
          aoSalvar={(r) => {
            qc.invalidateQueries({ queryKey: chaveLista });
            qc.setQueryData(["relatorios", "personalizados", r.id], r);
            toast("Relatório salvo");
            setSalvando(false);
            if (!salvo || salvo.id !== r.id) nav({ to: "/relatorios/personalizados/$id", params: { id: r.id } });
          }}
        />
      }
    />
  );
}

function EscolherFonte({ fontes, onEscolher }: { fontes: Fonte[]; onEscolher: (f: Fonte) => void }) {
  const [sel, setSel] = useState<string>("");
  const celular = useModoUI() === "celular";
  const nav = useNavigate();
  const corpo = fontes.length === 0 ? (
    <Empty icon={<Lock className="ic" />} title="Nenhuma fonte disponível" text="Seu grupo de acesso ainda não tem acesso a nenhum relatório que possa servir de fonte. Solicite ao administrador." />
  ) : (
    <div className="rel-pers-fonte reveal" data-testid="personalizado-fontes">
      <h2>Assunto do relatório</h2>
      <p>A fonte define os campos e filtros disponíveis. Apenas as fontes liberadas para o seu grupo de acesso são exibidas.</p>
      <div className="rel-fontes" role="radiogroup" aria-label="Fonte" {...radiosTeclado()}>
        {fontes.map((f) => (
          <button key={f.id} role="radio" aria-checked={sel === f.id} className="rel-fonte" onClick={() => setSel(f.id)} data-testid={`fonte-${f.id}`}>
            <b>{f.titulo}</b>
            <small>{f.colunas.length} campos</small>
          </button>
        ))}
      </div>
      <div className="acts">
        <Link to="/relatorios/personalizados" className="btn ghost">
          Cancelar
        </Link>
        <button className="btn primary" disabled={!sel} onClick={() => onEscolher(fontes.find((f) => f.id === sel)!)} data-testid="fonte-continuar">
          Continuar
        </button>
      </div>
    </div>
  );
  if (celular)
    return (
      <Suspense fallback={<Spinner />}>
        <CascaCelular nome="relatorio-fontes" titulo="Novo relatório" aoVoltar={() => void nav({ to: "/relatorios/personalizados" })}>
          {corpo}
        </CascaCelular>
      </Suspense>
    );
  return (
    <div className="rel-raiz">
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to="/relatorios">Relatórios</Link> · <Link to="/relatorios/personalizados">Personalizados</Link>
          </div>
          <h1>Novo relatório</h1>
        </div>
      </div>
      {corpo}
    </div>
  );
}

function celula(tipo: string, v: string, col: string) {
  if (v === "") return <span className="vazio">------</span>;
  if (tipo === "dinheiro") return brl(v);
  if (tipo === "percentual" || ["margem", "markup", "margem_venda"].includes(col)) return `${virgula(v)}%`;
  if (tipo === "numero") return virgula(v);
  if (tipo === "data" && dataIsoValida(v)) return fmtDiaISO(v);
  return v;
}

function Tela({ fonte, def, setDef, page, setPage, salvo, baseSalva, nome, meu, podeEditar, abrirSalvar, salvarModal, lojas, onDuplicar }: {
  fonte: Fonte; def: Def; setDef: (d: Def) => void; page: number; setPage: (n: number) => void; salvo?: Salvo; baseSalva?: Def; nome: string; meu: boolean; podeEditar: boolean;
  abrirSalvar: () => void; salvarModal: React.ReactNode; lojas: { id: string; nome: string }[]; onDuplicar: () => void;
}) {
  const { baixar, baixando, node: exportacaoNode, imprimir: autorizarImpressao, marca } = useExportacao();
  const [agendando, setAgendando] = useState(false);
  const set = (p: Partial<Def>) => setDef({ ...def, ...p });
  const numericas = fonte.colunas.filter((c) => ehNum(c.tipo) && !c.bloqueada);
  const formulas = def.formulas ?? [];
  const agrupar = def.agrupar ?? [];
  const sujo = !salvo || !igual(def, baseSalva);
  const temConteudo = def.colunas.length > 0 || formulas.length > 0 || !!def.pivot;

  // TROCA-LOJA-63: «Loja atual» é a desta tela. Prévia, arquivo e impressão não seguem a sessão que outra aba trocou.
  const lojaDaPrevia = useLojaDaTela();
  const definicao = lojaDaPrevia && !def.filtros?.loja_id && fonte.filtros.some((f) => f.id === "loja_id") ? { ...def, filtros: { ...def.filtros, loja_id: lojaDaPrevia } } : def;
  const entrada = (n: string) => ({ nome: n || salvo?.nome || "Prévia", visibilidade: "eu" as const, grupos: [], definicao });
  const resultado = useQuery({
    queryKey: ["relatorios", "personalizados", "gerar", definicao, page],
    queryFn: () => api.call(api.client.POST("/relatorios-personalizados/gerar", { params: { query: { page, per_page: POR_PAGINA } }, body: entrada(nome) })),
    enabled: temConteudo,
    placeholderData: keepPreviousData,
    retry: false,
  });
  const r: Resultado | undefined = temConteudo ? resultado.data : undefined;
  const ocultasSalvo = useQuery({
    queryKey: ["relatorios", "personalizados", salvo?.id, "ocultas"],
    queryFn: () => api.call(api.client.GET("/relatorios-personalizados/{id}/gerar", { params: { path: { id: salvo!.id }, query: { page: 1, per_page: 1 } } })),
    enabled: !!salvo,
    staleTime: 60_000,
  });
  const ocultas = ocultasSalvo.data?.colunas_ocultas ?? [];

  const alternarColuna = (id: string) => set({ colunas: def.colunas.includes(id) ? def.colunas.filter((c) => c !== id) : fonte.colunas.filter((c) => c.id === id || def.colunas.includes(c.id)).map((c) => c.id) });
  const exportar = (formato: "xlsx" | "csv") =>
    baixar(`/relatorios-personalizados/exportar?formato=${formato}`, { corpo: entrada(nome), nomePadrao: `relatorio.${formato}`, sucesso: "Arquivo exportado", falha: "Não foi possível exportar." });
  // PRINT-02: com motivo, aprovação ou identificação pedidos pela empresa, a impressão é autorizada antes
  const imprimir = () => {
    if (!r?.impressao_controlada) return window.print();
    void autorizarImpressao("/relatorios-personalizados/impressao", { corpo: entrada(nome), pedir: "/relatorios-personalizados/exportar/aprovacao" });
  };
  const filtros = def.filtros ?? {};
  const setFiltro = (k: string, v: string) => {
    const n = { ...filtros };
    if (v) n[k] = v;
    else delete n[k];
    set({ filtros: n });
  };
  const filtrosDisponiveis = fonte.filtros.filter((f) => f.id !== "de" && f.id !== "ate" && (!f.id.endsWith("_id") || f.id === "loja_id" || f.id === "vendedor_id"));
  const ativos = filtrosDisponiveis.filter((f) => filtros[f.id] !== undefined && f.id !== "loja_id");
  const periodo = def.periodo || "fixo";
  const paginas = Math.max(1, Math.ceil((r?.total ?? 0) / POR_PAGINA));
  const can = useCan();
  const vendedores = useFuncionarios({ enabled: filtrosDisponiveis.some((f) => f.id === "vendedor_id") && can("cadastros.funcionarios.ver") });
  const campoFiltro = (f: Fonte["filtros"][number]) => {
    const v = filtros[f.id] ?? "";
    if (f.id === "loja_id") return <Select value={v} onChange={(e) => setFiltro("loja_id", e.target.value)} placeholder="Loja atual" options={[{ value: "todas", label: "Todas as lojas" }, ...lojas.map((l) => ({ value: l.id, label: l.nome }))]} aria-label="Loja" />;
    if (f.tipo === "escolha") return <Select value={v} onChange={(e) => setFiltro(f.id, e.target.value)} placeholder="Todos" options={f.opcoes.map((o) => ({ value: o.valor, label: o.rotulo }))} aria-label={f.rotulo} data-testid={`pfiltro-${f.id}`} />;
    if (f.id === "vendedor_id") return <SelectBusca value={v} onChange={(e) => setFiltro(f.id, e.target.value)} placeholder="Todos" options={(vendedores.data?.items ?? []).map((x) => ({ value: x.id, label: x.nome }))} aria-label={f.rotulo} />;
    return <Input type={f.tipo === "data" ? "date" : "text"} value={v} onChange={(e) => setFiltro(f.id, e.target.value)} aria-label={f.rotulo} data-testid={`pfiltro-${f.id}`} />;
  };
  const novaFormula = () => {
    const usados = new Set(formulas.map((f) => f.id));
    let n = 1;
    while (usados.has(`f${n}`)) n++;
    set({ formulas: [...formulas, { id: `f${n}`, titulo: `Cálculo ${n}`, expressao: "", tipo: "numero" }] });
  };
  const mudarFormula = (i: number, p: Partial<Formula>) => set({ formulas: formulas.map((f, j) => (j === i ? { ...f, ...p } : f)) });
  const medidas = [...numericas.map((c) => ({ value: c.id, label: c.titulo })), ...formulas.map((f) => ({ value: f.id, label: `${f.titulo} (fórmula)` })), { value: "qtd_linhas", label: "Quantidade de linhas" }];
  const datas = fonte.colunas.filter((c) => c.tipo === "data" && !c.bloqueada);
  const colunasResultado = r?.colunas ?? [];
  const erro = resultado.isError ? (msgErroLeitura(resultado.error, "Não foi possível gerar o relatório.")) : "";
  const titulo = salvo?.nome ?? (nome || "Novo relatório");
  const grafico = def.visual === "grafico" && r?.grafico;
  const podeExportar = !baixando && !((!r || r.linhas.length === 0) && !ehProblema(resultado.error, "aprovacao_necessaria"));
  const max = Math.max(1, ...(r?.grafico?.pontos ?? []).map((p) => Math.abs(Number(p.valor))));

  const celular = useModoUI() === "celular";
  const nav = useNavigate();
  const campos = (
    <aside className="rel-painel rel-noprint" aria-label="Campos" data-testid="pers-campos">
          <h3>Fonte</h3>
          <div className="rel-fonte-atual">
            <b>{fonte.titulo}</b>
          </div>
          <h3>Campos</h3>
          <div className="campos" role="group" aria-label="Campos">
            {fonte.colunas.map((c) =>
              c.bloqueada ? (
                <span key={c.id} className="campo-it bloq" title="Precisa da permissão «Ver custo, lucro e margem» (relatorios.custos.ver)">
                  <Lock className="ic" />
                  <span className="t">{c.titulo}</span>
                </span>
              ) : (
                <label key={c.id} className="campo-it">
                  <input type="checkbox" checked={def.colunas.includes(c.id)} onChange={() => alternarColuna(c.id)} data-testid={`pcampo-${c.id}`} />
                  <span className="t">{c.titulo}</span>
                  {agrupar.includes(c.id) && <span className="k">{agrupar.indexOf(c.id) + 1}º grupo</span>}
                  {ehNum(c.tipo) && def.colunas.includes(c.id) && (agrupar.length > 0 || def.total_geral) && (
                    <select className="agg" value={def.agregacoes?.[c.id] ?? "soma"} onChange={(e) => set({ agregacoes: { ...def.agregacoes, [c.id]: e.target.value } })} aria-label={`Agregação de ${c.titulo}`} data-testid={`pagg-${c.id}`}>
                      {AGREGACOES.map((a) => (
                        <option key={a.value} value={a.value}>
                          {a.label}
                        </option>
                      ))}
                    </select>
                  )}
                </label>
              ),
            )}
          </div>
          {fonte.colunas.some((c) => c.bloqueada) && (
            <p className="rel-nota">
              <Lock className="ic" /> Custo, lucro e margem exigem a permissão «Ver custo, lucro e margem».
            </p>
          )}
        </aside>
  );
  const controlesDeFiltro = (
    <div className="chips" role="group" aria-label="Filtros">
              <label className="fchip">
                <span className="l">Período</span>
                <select value={periodo} onChange={(e) => set({ periodo: e.target.value as Def["periodo"] })} aria-label="Período" data-testid="pers-periodo">
                  {PERIODOS.map((p) => (
                    <option key={p.value} value={p.value}>
                      {p.label}
                    </option>
                  ))}
                </select>
              </label>
              {periodo === "fixo" && fonte.filtros.some((f) => f.id === "de") && (
                <>
                  <Input type="date" value={filtros.de ?? ""} onChange={(e) => setFiltro("de", e.target.value)} aria-label="De" data-testid="pers-de" />
                  <Input type="date" value={filtros.ate ?? ""} onChange={(e) => setFiltro("ate", e.target.value)} aria-label="Até" data-testid="pers-ate" />
                </>
              )}
              {fonte.filtros.some((f) => f.id === "loja_id") && <div className="fchip">{campoFiltro(fonte.filtros.find((f) => f.id === "loja_id")!)}</div>}
              {ativos.map((f) => (
                <span key={f.id} className="fchip">
                  <span className="l">{f.rotulo}</span>
                  {campoFiltro(f)}
                  <button className="x" onClick={() => setFiltro(f.id, "")} aria-label={`Remover filtro ${f.rotulo}`}>
                    <X className="ic" />
                  </button>
                </span>
              ))}
              <Popover
                trigger={({ toggle, ref, open }) => (
                  <button ref={ref} className="btn" onClick={toggle} aria-expanded={open} data-testid="pers-add-filtro">
                    <Funnel className="ic" /> Filtro
                  </button>
                )}
              >
                {(close) => (
                  <>
                    {filtrosDisponiveis.filter((f) => f.id !== "loja_id" && !ativos.includes(f)).map((f) => (
                      <button key={f.id} className="it rel-it" onClick={() => (close(), set({ filtros: { ...filtros, [f.id]: f.tipo === "escolha" ? (f.opcoes[0]?.valor ?? " ") : " " } }))}>
                        {f.rotulo}
                      </button>
                    ))}
                  </>
                )}
              </Popover>
            </div>
  );
  const abas = <Tabs items={[{ value: "tabela", label: <><Table className="ic" /> Tabela</> }, { value: "grafico", label: <><ChartBar className="ic" /> Gráfico</> }]} value={(def.visual ?? "tabela") as "tabela" | "grafico"} onChange={(v) => set({ visual: v })} />;
  const opcoesDeAgrupamento = (
    <>
            <div className="linha-ctrl">
              <span>
                <span className="lb">Agrupar por</span>{" "}
                {[0, 1].map((i) => (
                  <select key={i} value={agrupar[i] ?? ""} disabled={i === 1 && !agrupar[0]} onChange={(e) => {
                    const novo = [...agrupar];
                    if (e.target.value) novo[i] = e.target.value;
                    else novo.splice(i, 1);
                    set({ agrupar: novo.filter(Boolean), colunas: e.target.value && !def.colunas.includes(e.target.value) ? [...def.colunas, e.target.value] : def.colunas });
                  }} aria-label={i === 0 ? "Agrupar por, primeiro nível" : "Agrupar por, segundo nível"} data-testid={`pers-agrupar-${i + 1}`}>
                    <option value="">{i === 0 ? "Sem agrupamento" : "Depois por…"}</option>
                    {fonte.colunas.filter((c) => !c.bloqueada && !agrupar.includes(c.id) || c.id === agrupar[i]).map((c) => (
                      <option key={c.id} value={c.id}>
                        {c.titulo}
                      </option>
                    ))}
                  </select>
                ))}
              </span>
              <label className="rel-check">
                <input type="checkbox" checked={!!def.total_geral} onChange={(e) => set({ total_geral: e.target.checked })} data-testid="pers-total" /> Total geral
              </label>
              <label className="rel-check">
                <input type="checkbox" checked={!!def.pivot} disabled={datas.length === 0 || medidas.length === 0} onChange={(e) => set({ pivot: e.target.checked ? { data: datas[0].id, medida: medidas[0].value, agregacao: "soma" } : undefined })} data-testid="pers-pivot" /> Meses como colunas
              </label>
              {!celular && <><span style={{ flex: 1 }} />{abas}</>}
            </div>
            {def.pivot && (
              <div className="linha-ctrl" data-testid="pers-pivot-opcoes">
                <label>
                  <span className="lb">Meses de</span>{" "}
                  <select value={def.pivot.data} onChange={(e) => set({ pivot: { ...def.pivot!, data: e.target.value } })} aria-label="Coluna dos meses">
                    {datas.map((c) => (
                      <option key={c.id} value={c.id}>
                        {c.titulo}
                      </option>
                    ))}
                  </select>
                </label>
                <label>
                  <span className="lb">Valor</span>{" "}
                  <select value={def.pivot.medida} onChange={(e) => set({ pivot: { ...def.pivot!, medida: e.target.value } })} aria-label="Valor da tabela dinâmica" data-testid="pers-pivot-medida">
                    {medidas.map((m) => (
                      <option key={m.value} value={m.value}>
                        {m.label}
                      </option>
                    ))}
                  </select>
                </label>
                <label>
                  <span className="lb">Resumir por</span>{" "}
                  <select value={def.pivot.agregacao ?? "soma"} onChange={(e) => set({ pivot: { ...def.pivot!, agregacao: e.target.value as "soma" } })} aria-label="Resumo da tabela dinâmica">
                    {AGREGACOES.slice(0, 3).map((a) => (
                      <option key={a.value} value={a.value}>
                        {a.label}
                      </option>
                    ))}
                  </select>
                </label>
              </div>
            )}
            <details className="rel-formulas" open={formulas.length > 0}>
              <summary data-testid="pers-formulas-titulo">Fórmulas ({formulas.length})</summary>
              {formulas.map((f, i) => (
                <div key={f.id} className="rel-formula" data-testid={`pformula-${f.id}`}>
                  <Input value={f.titulo} onChange={(e) => mudarFormula(i, { titulo: e.target.value })} aria-label="Nome da coluna calculada" maxLength={40} />
                  <Input value={f.expressao} onChange={(e) => mudarFormula(i, { expressao: e.target.value })} placeholder="([valor]-[custo])/[valor]*100" aria-label="Fórmula" data-testid="pformula-expr" />
                  <select value={f.tipo ?? "numero"} onChange={(e) => mudarFormula(i, { tipo: e.target.value as Formula["tipo"] })} aria-label="Formato">
                    <option value="numero">Número</option>
                    <option value="dinheiro">Dinheiro</option>
                    <option value="percentual">Percentual</option>
                  </select>
                  <button className="icon-btn" onClick={() => set({ formulas: formulas.filter((_, j) => j !== i) })} aria-label={`Remover ${f.titulo}`}>
                    <X className="ic" />
                  </button>
                </div>
              ))}
              <p className="rel-nota">
                Use as colunas numéricas entre colchetes, com + − × ÷ e parênteses, e as funções abs, round, min, max e media. Colunas disponíveis:{" "}
                {numericas.map((c) => `[${c.id}]`).join(" ")}
                {agrupar.length > 0 ? " [qtd_linhas]" : ""}. Divisão por zero deixa a célula vazia.
              </p>
              <button className="btn" onClick={novaFormula} disabled={formulas.length >= 10} data-testid="pers-nova-formula">
                <Plus className="ic" /> Nova fórmula
              </button>
            </details>
    </>
  );
  const corpoDoResultado = (
    <>
          {erro ? (
            <div className="rel-aviso erro" role="alert" data-testid="pers-erro">
              {erro}
            </div>
          ) : !temConteudo ? (
            <Empty icon={<Table className="ic" />} title="Marque ao menos um campo" text="Selecione os campos na lista ao lado para ver o relatório." />
          ) : !r && resultado.isPaused ? (
            <SemRede q={resultado} />
          ) : resultado.isLoading || !r ? (
            <Spinner />
          ) : r.linhas.length === 0 ? (
            <Empty icon={<MagnifyingGlass className="ic" />} title="Nenhum resultado com estes filtros" text="Altere o período ou remova um filtro." />
          ) : grafico && r.grafico ? (
            <div className="rel-pers-grafico" data-testid="pers-grafico">
              <h2>{r.grafico.titulo}</h2>
              {r.grafico.pontos.map((p) => (
                <div key={p.rotulo} className="b">
                  <span>{p.rotulo}</span>
                  <div className="bar">
                    <i style={{ transform: `scaleX(${Math.max(0, Math.abs(Number(p.valor)) / max)})` }} />
                  </div>
                  <span className="num">{brl(p.valor)}</span>
                </div>
              ))}
              {(def.visual === "grafico" && !r.grafico) || null}
            </div>
          ) : (
            <>
              {def.visual === "grafico" && <p className="rel-nota">O gráfico aparece quando o relatório tem agrupamento. Mostrando a tabela.</p>}
              {(r.meses_omitidos ?? 0) > 0 && (
                <p className="rel-nota" role="status" data-testid="pers-meses-omitidos">
                  {plural(r.meses_omitidos ?? 0, "O mês mais antigo não é exibido", `Os ${r.meses_omitidos} meses mais antigos não são exibidos`)} nas colunas; o Total soma todos.
                </p>
              )}
              <div className="rel-bloco-h">
                <span data-testid="pers-total-linhas">{r.total === 1 ? "1 linha" : `${numeroAte(r.total, 3)} linhas`}</span>
              </div>
              <div className="table-wrap">
                <table aria-label={titulo} className={`rel-tabela rel-pers-tabela${celular ? " rel16-tabela-cards" : ""}`} data-testid="pers-tabela">
                  <thead>
                    <tr>
                      {colunasResultado.map((c) => (
                        <th key={c.id} className={ehNum(c.tipo) || c.tipo === "percentual" ? "r" : ""}>
                          {c.titulo}
                        </th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {r.linhas.map((l, i) => (
                      <tr key={i} className={r.tipos_linha[i] === "total" ? "tot" : r.tipos_linha[i] === "subtotal" ? "sub" : undefined} data-tipo={r.tipos_linha[i]}>
                        {colunasResultado.map((c, j) => (
                          <td key={c.id} data-label={c.titulo} className={ehNum(c.tipo) || c.tipo === "percentual" ? "r num" : ""}>
                            {celula(c.tipo, l[j] ?? "", c.id)}
                          </td>
                        ))}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              {paginas > 1 && (
                <div className="pager rel-noprint">
                  <BotoesPagina pagina={page} total={r?.total} tamanho={POR_PAGINA} paginar={setPage}
                    meio={<span>Página {page} de {paginas}</span>} />
                </div>
              )}
            </>
          )}
    </>
  );
  const avisos = (
    <>
      {/* ROB-77: sem isto o filtro de vendedor ficava vazio e o aviso de colunas escondidas sumia, sem dizer que a leitura falhou */}
      <div className="rel-noprint">
        <ErroOpcoes q={vendedores} oque="os vendedores" />
        <ErroOpcoes q={ocultasSalvo} oque="o aviso das colunas escondidas" />
      </div>
      {ocultas.length > 0 && (
        <div className="rel-aviso rel-noprint" role="status" data-testid="pers-ocultas">
          <Lock className="ic" />
          <div>
            <b>{ocultas.length === 1 ? "1 coluna escondida." : `${ocultas.length} colunas escondidas.`}</b> Este relatório tem {ocultas.join(", ")}, que exigem a permissão «Ver custo, lucro e margem». Para você, o relatório é exibido sem elas, na tela e no arquivo.
          </div>
        </div>
      )}

    </>
  );
  const janelas = (
    <>
      {exportacaoNode}
      {salvo && <AgendarEnvio aberto={agendando} onFechar={() => setAgendando(false)} nomeSugerido={salvo.nome} origem={{ tipo: "personalizado", personalizadoId: salvo.id }} />}
    </>
  );
  const cabecalhoDeImpressao = (
    <div className="rel-print-cab">
      <b>{titulo}</b>
      Fonte: {fonte.titulo} · gerado em {fmtDataHoraSeg(new Date())}
    </div>
  );

  // As janelas ficam fora da troca de vista: girar o aparelho não fecha nem zera o que está aberto. A marca de impressão é a
  // exceção: o bloqueio da folha sem identificação (PRINT-02) só vale com ela filha direta de `.rel-raiz`, nas duas vistas.
  return (
    <>
      {janelas}
      {celular ? (
        <Suspense fallback={<Spinner />}>
          <PersonalizadoCelular
            marca={marca(r?.impressao_controlada)}
            titulo={titulo}
            subtitulo={`${fonte.titulo} · ${PERIODOS.find((p) => p.value === periodo)?.label ?? periodo}`}
            aoVoltar={() => void nav({ to: "/relatorios/personalizados" })}
            avisos={<>{cabecalhoDeImpressao}{avisos}</>}
            campos={campos}
            filtros={controlesDeFiltro}
            agrupar={opcoesDeAgrupamento}
            abas={abas}
            resultado={corpoDoResultado}
            totalCampos={def.colunas.length}
            totalFiltros={ativos.length}
            salvar={podeEditar && meu ? { rotulo: salvo && !sujo ? "Salvo" : "Salvar", desabilitado: !temConteudo, aoTocar: abrirSalvar } : undefined}
            duplicar={podeEditar && salvo && !meu ? onDuplicar : undefined}
            agendar={salvo ? { desabilitado: sujo, motivo: sujo ? SALVE_ANTES : undefined, aoTocar: () => setAgendando(true) } : undefined}
            podeImprimir={!!r && r.linhas.length > 0}
            imprimir={imprimir}
            podeExportar={podeExportar}
            exportar={exportar}
          />
        </Suspense>
      ) : (
    <div className="rel-raiz">
      {marca(r?.impressao_controlada)}
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to="/relatorios">Relatórios</Link> · <Link to="/relatorios/personalizados">Personalizados</Link> · {fonte.titulo}
          </div>
          <h1 data-testid="personalizado-titulo">{titulo}</h1>
          {salvo && (
            <small className="rel-nota" style={{ margin: "2px 0 0" }}>
              {meu ? "Salvo por você" : `Compartilhado por ${salvo.criado_por_nome}`} · {salvo.visibilidade === "eu" ? "visível apenas para você" : salvo.visibilidade === "todos" ? "visível a todos com acesso à fonte" : `grupos: ${salvo.grupos_nomes.join(", ")}`}
            </small>
          )}
        </div>
        <div className="actions rel-noprint">
          <button className="btn" onClick={imprimir} disabled={!r || r.linhas.length === 0} data-testid="pers-imprimir">
            <Printer className="ic" /> Imprimir / PDF
          </button>
          <Popover
            trigger={({ toggle, ref, open }) => (
              <button ref={ref} className="btn" onClick={toggle} aria-expanded={open} disabled={!podeExportar} data-testid="pers-exportar">
                <FileXls className="ic" /> Exportar
              </button>
            )}
          >
            {(close) => (
              <>
                <button className="it rel-it" onClick={() => (close(), exportar("xlsx"))} data-testid="pers-exportar-xlsx">
                  <FileXls className="ic" /> Planilha (.xlsx)
                </button>
                <button className="it rel-it" onClick={() => (close(), exportar("csv"))} data-testid="pers-exportar-csv">
                  <FileXls className="ic" /> CSV
                </button>
              </>
            )}
          </Popover>
          {salvo && (
            <>
              <button className="btn" onClick={() => setAgendando(true)} disabled={sujo} title={sujo ? SALVE_ANTES : undefined} aria-describedby={sujo ? "pers-agendar-motivo" : undefined} data-testid="pers-agendar">
                <CalendarCheck className="ic" /> Agendar envio
              </button>
              {sujo && <Motivo id="pers-agendar-motivo">{SALVE_ANTES}</Motivo>}
            </>
          )}
          {podeEditar && meu && (
            <button className="btn primary" onClick={abrirSalvar} disabled={!temConteudo} data-testid="pers-salvar">
              {salvo && !sujo ? "Salvo" : "Salvar"}
            </button>
          )}
          {podeEditar && salvo && !meu && (
            <button className="btn primary" onClick={onDuplicar} data-testid="pers-duplicar">
              Duplicar para mim
            </button>
          )}
        </div>
      </div>
      {cabecalhoDeImpressao}

      {avisos}
      <div className="rel-mont reveal">
        {campos}

        <div className="rel-mont-corpo">
          <div className="rel-ctrl rel-noprint">
            {controlesDeFiltro}
            {opcoesDeAgrupamento}
          </div>

          {corpoDoResultado}
        </div>
      </div>
    </div>
      )}
      {salvarModal}
    </>
  );
}

function SalvarModal({ aberto, fechar, nome, setNome, vis, setVis, grupos, setGrupos, salvo, def, aoSalvar }: {
  aberto: boolean; fechar: () => void; nome: string; setNome: (v: string) => void; vis: Salvo["visibilidade"]; setVis: (v: Salvo["visibilidade"]) => void;
  grupos: string[]; setGrupos: (v: string[]) => void; salvo?: Salvo; def: Def; aoSalvar: (r: Salvo) => void;
}) {
  const toast = useToast();
  const Caixa = useModoUI() === "celular" ? CaixaCelular : null;
  const lista = useQuery({ queryKey: ["relatorios", "personalizados", "grupos"], queryFn: () => api.call(api.client.GET("/relatorios-personalizados/grupos")), enabled: aberto, staleTime: 60_000 });
  const [erro, setErro] = useState("");
  const corpo = { nome: nome.trim(), visibilidade: vis, grupos: vis === "grupos" ? grupos : [], definicao: def };
  const salvar = useMutation({
    mutationFn: () => (salvo ? api.call(api.client.PUT("/relatorios-personalizados/{id}", { params: { path: { id: salvo.id } }, body: corpo })) : api.call(api.client.POST("/relatorios-personalizados", { body: corpo }))),
    onSuccess: aoSalvar,
    onError: (e) => {
      const msg = msgErroSimples(e, "Não foi possível salvar.");
      setErro(msg);
      toast(msg, "erro");
    },
  });
  const titulo = salvo ? "Salvar relatório" : "Salvar relatório novo";
  const rodape = (
        <>
          <button className="btn ghost" onClick={fechar}>
            Cancelar
          </button>
          <button className="btn primary" onClick={() => (setErro(""), salvar.mutate())} disabled={!nome.trim() || (vis === "grupos" && grupos.length === 0) || salvar.isPending} data-testid="pers-salvar-confirmar">
            Salvar
          </button>
        </>
  );
  const miolo = (
      <div className="rel-salvar">
        <Field label="Nome do relatório" req error={erro && /nome/i.test(erro) ? erro : undefined}>
          <Input value={nome} onChange={(e) => setNome(e.target.value)} maxLength={80} placeholder="Ex.: Margem por cliente" data-testid="pers-nome" autoFocus />
        </Field>
        <fieldset className="rel-vis">
          <legend>Visibilidade</legend>
          {[
            { v: "eu", t: "Apenas eu", d: "Apenas você abre este relatório." },
            { v: "todos", t: "Todos com acesso à fonte", d: "Quem tem a permissão do relatório de origem pode abri-lo; o custo aparece apenas para quem pode ver custos." },
            { v: "grupos", t: "Grupos de acesso", d: "Apenas os grupos selecionados (com acesso à fonte)." },
          ].map((o) => (
            <label key={o.v} className="rel-vis-op">
              <input type="radio" name="vis" checked={vis === o.v} onChange={() => setVis(o.v as Salvo["visibilidade"])} data-testid={`pers-vis-${o.v}`} />
              <span>
                <b>{o.t}</b>
                <small>{o.d}</small>
              </span>
            </label>
          ))}
          {vis === "grupos" && (
            <div className="rel-vis-grupos" data-testid="pers-grupos">
              <ErroOpcoes q={lista} oque="os grupos de acesso" />
              {(lista.data ?? []).map((g) => (
                <label key={g.id}>
                  <input type="checkbox" checked={grupos.includes(g.id)} onChange={() => setGrupos(grupos.includes(g.id) ? grupos.filter((x) => x !== g.id) : [...grupos, g.id])} />
                  {g.nome}
                </label>
              ))}
            </div>
          )}
        </fieldset>
        {erro && !/nome/i.test(erro) && <p role="alert" className="err">{erro}</p>}
      </div>
  );
  if (Caixa)
    return (
      <Suspense fallback={null}>
        <Caixa aberta={aberto} titulo={titulo} onFechar={fechar} rodape={rodape}>
          {miolo}
        </Caixa>
      </Suspense>
    );
  return (
    <Modal open={aberto} onClose={fechar} title={titulo} footer={rodape}>
      {miolo}
    </Modal>
  );
}
