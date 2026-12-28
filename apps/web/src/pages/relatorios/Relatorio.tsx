import { usePrefLocal } from "../../lib/prefs-local";
import { ehSemPermissao, msgErroLeitura } from "../../lib/erro";
import { ehProblema, type Schemas } from "@nitrous/api-client";
import { CalendarBlank, CalendarCheck, CaretDown, CaretUp, FileXls, Funnel, MagnifyingGlass, Megaphone, Printer, Rows, UsersThree } from "@phosphor-icons/react";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useParams } from "@tanstack/react-router";
import { useMemo, useState, type ReactNode } from "react";
import { brl } from "../../lib/format";
import { api, useCan, useMe } from "../../lib/session";
import { Empty, Field, Input, Popover, Select, Spinner, Tabs, ThOrdenavel, useToast } from "../../ui/ui";
import { useExportacao } from "../../ui/useExportacao";
import { ColunasMenu } from "../../ui/ColunasMenu";
import { ErroCarregar, ErroOpcoes, opcoesFalharam } from "../../ui/ErroCarregar";
import { AnelPorcento } from "../../ui/AnelPorcento";
import { nomeGrupo, useCatalogo, type RelatorioColuna, type RelatorioInfo } from "./comum";
import { CarteiraRisco } from "./CarteiraRisco";
import { CelulaProduto } from "../../ui/LinhaProduto";
import { ClientesInativos } from "./ClientesInativos";
import { CustosCompras } from "./CustosCompras";
import { Pareto } from "./Pareto";
import { AgendarEnvio } from "./AgendarEnvio";
import { numeroAte, virgula } from "../../lib/numeros";
import { fmtDataHoraSeg, fmtDiaISO, hojeISO, intervaloDaSemana, intervaloDoMes, mesISO } from "../../lib/datas";
import { dataIsoValida } from "../../lib/validacao";
import { AgingGrafico, AgingRanking } from "./Aging";
import { listarCentros, listarFormas, QK_CENTROS, QK_FORMAS, STALE_LISTAS_APOIO, useFuncionarios } from "../../lib/listas-apoio";
import { BotoesPagina } from "../../ui/Paginacao";
import { SelectBusca } from "../../ui/SelectBusca";

type Resultado = Schemas["RelatorioResultado"];
type Cartao = Schemas["RelatorioCartao"];
type Filtros = Record<string, string>;

/** EST-03: colunas que a tela sempre pede ao servidor para o botão «Gerar ajuste» e nunca mostra. */
const INTEGRIDADE_EXTRAS = ["item_id", "loja_id", "ajuste"];
const INTEGRIDADE_OCULTAS = ["item_id", "loja_id"];

const chaveColunas = (id: string) => `nitrous.relatorio.colunas.${id}`;

/** Colunas que o usuário escolheu, guardadas no navegador (sem migration). Só vale id que ainda existe. */
const colunasPadrao = (r: RelatorioInfo) => r.colunas.filter((c) => c.padrao).map((c) => c.id);
const colunasValidas = (r: RelatorioInfo) => (v: unknown): v is string[] =>
  Array.isArray(v) && r.colunas.some((c) => v.includes(c.id));
const soExistentes = (r: RelatorioInfo, salvo: string[]) => r.colunas.filter((c) => salvo.includes(c.id)).map((c) => c.id);

const dataBR = (s: string) => (dataIsoValida(s) ? fmtDiaISO(s) : s);

type Atalho = { rotulo: string; faixa: () => [string, string] };
const par = ({ de, ate }: { de: string; ate: string }): [string, string] => [de, ate];
const ATALHOS: Atalho[] = [
  { rotulo: "Hoje", faixa: () => [hojeISO(), hojeISO()] },
  { rotulo: "Esta semana", faixa: () => par(intervaloDaSemana(1)) },
  { rotulo: "Mês passado", faixa: () => mes(-1) },
  { rotulo: "Este mês", faixa: () => mes(0) },
  { rotulo: "Próximo mês", faixa: () => mes(1) },
];
// A Curva ABC tem atalhos próprios: o período vai de mês a mês e cobre no máximo 12 meses.
const ATALHOS_ABC: Atalho[] = [
  { rotulo: "Mês passado", faixa: () => mes(-1) },
  { rotulo: "Este mês", faixa: () => mes(0) },
  { rotulo: "Últimos 6 meses", faixa: () => ultimosMeses(6) },
  { rotulo: "Últimos 12 meses", faixa: () => ultimosMeses(12) },
];
const mes = (desloc: number) => par(intervaloDoMes(desloc));
const ultimosMeses = (n: number): [string, string] => [intervaloDoMes(-(n - 1)).de, intervaloDoMes(0).ate];

/** Filtros que já vêm preenchidos: nos relatórios de vendas e financeiros, o mês atual e as caixas da referência que o relatório tem. */
function filtrosIniciais(info: RelatorioInfo): Filtros {
  if (info.id === "aniversariantes") return { mes: String(Number(mesISO().slice(5))) };
  if (info.id === "contas-bancarias") return {ate: hojeISO()};
  if (info.grupo !== "vendas" && info.grupo !== "financeiro" && info.grupo !== "logs" && info.grupo !== "fiscal") return {};
  const tem = (id: string) => info.filtros.some((f) => f.id === id);
  // o aging não tem período: conta os dias até a data-base (hoje)
  const f: Filtros = tem("de") ? { de: mes(0)[0], ate: mes(0)[1] } : {};
  if (tem("comissao_percentual")) f.comissao_percentual = "sim";
  if (tem("comissao_valor")) f.comissao_valor = "nao";
  if (tem("exibir_comissao_bruta")) f.exibir_comissao_bruta = "nao";
  if (tem("considerar_frete")) f.considerar_frete = tem("comissao_valor") ? "nao" : "sim";
  if (tem("considerar_devolucoes")) f.considerar_devolucoes = "nao";
  if (tem("detalhado")) f.detalhado = "sim";
  if (tem("exibir_canal")) f.exibir_canal = "nao";
  // «Agrupar» nasceu nos itens vendidos (por cliente ou por venda); os outros relatórios com a caixa têm opções próprias (plano, etapa…) e
  // recusam «cliente» com 422: só os que oferecem «cliente» começam assim, os demais seguem o padrão do servidor
  if (info.filtros.find((x) => x.id === "agrupar")?.opcoes?.some((o) => o.valor === "cliente")) f.agrupar = "cliente";
  const ordenar = info.filtros.find((x) => x.id === "ordenar_por");
  if (ordenar) f.ordenar_por = ordenar.opcoes[0]?.valor ?? "";
  if (tem("exibir_transferencias")) f.exibir_transferencias = "nao";
  if (tem("saldo_anterior")) f.saldo_anterior = "nao";
  if (info.grupo === "fiscal" && tem("situacao")) f.situacao = "autorizada";
  return f;
}

const valorCartao = (c: Cartao) => (c.tipo === "dinheiro" ? brl(c.valor) : c.valor);

// valor negativo em relatório financeiro (a pagar, saídas) sai vermelho; nos demais relatórios não muda
const negativoVermelho = (valor: string, vermelho: boolean) => (vermelho && valor.startsWith("-") ? "rel-neg" : undefined);

// Classe da Curva ABC: A verde, B amarelo, C vermelho.
const SELO_CLASSE: Record<string, string> = { A: "s-ok", B: "s-wait", C: "s-cancel" };

// Selos de valor fixo: segmentos do RFM e situação de «Quem deve comprar».
// Por coluna, para um valor igual em outro relatório (ex.: «Em risco» da carteira) não herdar a cor daqui.
const SELO_VALOR: Record<string, Record<string, string>> = {
  segmento: { "Campeões": "s-ok", "Fiéis": "s-ok", Promissores: "s-novo", "Em risco": "s-vencer", Hibernando: "s-wait", Perdidos: "s-atraso" },
  situacao: { Atrasado: "s-atraso", "Chega em breve": "s-vencer" },
};

// Colunas de variação percentual sobre o período de comparação (Comparar lojas).
const COLUNAS_VARIACAO = new Set(["var_receita", "var_sobra"]);

function Celula({ col, v, vermelho = false }: { col: RelatorioColuna; v: string; vermelho?: boolean }) {
  if (v === "") return <span className="vazio">------</span>;
  if (col.id === "classe") return <span className={`status ${SELO_CLASSE[v] ?? "s-draft"}`} data-testid="rel-classe">{v}</span>;
  if (col.id === "porcentagem" || col.id === "pct_acumulada" || ["margem", "markup", "margem_venda"].includes(col.id)) return <>{virgula(v)}%</>;
  // Comparar lojas: a variação sobre o período de comparação leva sinal e cor.
  if (COLUNAS_VARIACAO.has(col.id)) return <span className={v.startsWith("-") ? "rel-neg" : undefined}>{v.startsWith("-") ? "" : "+"}{virgula(v)}%</span>;
  // Sobra por pedido: cada alerta vira um selo (prejuízo vermelho) e a sobra negativa sai vermelha.
  if (col.id === "alerta") return <>{v.split(" · ").map((a) => <span key={a} className={`status ${a === "Prejuízo" ? "s-cancel" : a === "Sem custo" ? "s-wait" : "s-draft"}`} style={{ marginRight: 4 }}>{a}</span>)}</>;
  if (col.tipo === "dinheiro") return <span className={negativoVermelho(v, vermelho || col.id === "sobra")}>{brl(v)}</span>;
  // Sobra enganosa: sem custo cadastrado a sobra é só a receita, e o selo avisa.
  if (col.id === "aviso") return <span className="status s-wait" data-testid="rel-sem-custo">{v}</span>;
  if (col.tipo === "selo") return <span className={`status ${SELO_VALOR[col.id]?.[v] ?? "s-draft"}`} data-testid={`rel-selo-${col.id}`}>{v}</span>;
  // Campo extra numérico: a API manda o decimal com ponto; a tela mostra em pt-BR, como o cadastro.
  if (col.tipo === "numero" && col.id.startsWith("extra_") && Number.isFinite(Number(v))) return <>{numeroAte(Number(v), 20)}</>;
  return <>{col.tipo === "data" ? dataBR(v) : v}</>;
}

export function RelatorioTela() {
  const { id } = useParams({ strict: false }) as { grupo: string; id: string };
  const cat = useCatalogo();
  if (cat.isLoading) return <Spinner />;
  const info = cat.data?.find((r) => r.id === id);
  const raiz = (el: ReactNode) => <div className="rel-raiz">{el}</div>;
  if (!info && opcoesFalharam(cat)) return raiz(<ErroCarregar q={cat} oque="o relatório" />);
  if (!info) {
    return raiz(<Empty icon={<MagnifyingGlass className="ic" />} title="Relatório não encontrado" text="Ele não existe ou você não tem permissão para vê-lo." action={<Link to="/relatorios" className="btn">Todos os relatórios</Link>} />);
  }
  if (info.id === "carteira-em-risco") return raiz(<CarteiraRisco />);
  if (info.id === "custo-que-subiu" || info.id === "custo-defasado") return raiz(<CustosCompras key={info.id} modo={info.id === "custo-que-subiu" ? "subiu" : "defasado"} />);
  return info.id === "clientes-inativos" ? raiz(<ClientesInativos />) : <RelatorioCorpo key={info.id} info={info} />;
}

function RelatorioCorpo({ info }: { info: RelatorioInfo }) {
  const toast = useToast();
  const { baixar, baixando, node: exportacaoNode, imprimir: autorizarImpressao, marca } = useExportacao();
  const can = useCan();
  const me = useMe();
  const [guardadas, setColunas] = usePrefLocal<string[]>(chaveColunas(info.id), colunasPadrao(info), colunasValidas(info));
  const colunas = useMemo(() => info.id === "contas-bancarias" ? ["conta", "saldo"] : soExistentes(info, guardadas), [info, guardadas]);
  const [rascunho, setRascunho] = useState<Filtros>(() => filtrosIniciais(info));
  const [filtros, setFiltros] = useState<Filtros>(() => filtrosIniciais(info));
  const [abertos, setAbertos] = useState<Set<number>>(new Set());
  const [agendando, setAgendando] = useState(false);
  const [gerado, setGerado] = useState(info.abre_gerado);
  const [avancada, setAvancada] = useState(false);
  const [aba, setAba] = useState(0);
  const [vista, setVista] = useState<"tabela" | "grafico">("tabela");
  const [recolhidas,setRecolhidas]=useState<Set<string>>(new Set());
  const [page, setPage] = useState(1);
  const [perPage, setPerPage] = useState(25);
  const [sort, setSort] = useState<{ campo: string; ordem: "asc" | "desc" }>({ campo: info.ordem_padrao, ordem: info.ordem_desc ? "desc" : "asc" });
  const temPeriodo = info.filtros.some((f) => f.id === "de") && info.filtros.some((f) => f.id === "ate");
  const vendedores = useFuncionarios({ enabled: info.filtros.some((f) => (f.tipo === "vendedor" || f.id === "vendedor_id")) && can("cadastros.funcionarios.ver") });

  const qc = useQueryClient();
  const fontes = useQuery({
    queryKey: ["relatorio-vendas-filtros", info.id], enabled: (info.grupo === "vendas" || info.grupo === "financeiro" || info.filtros.some((f) => f.id === "tag_id")) && avancada,
    queryFn: async () => {
      const fontes: Record<string, string> = {cliente_id:"/clientes", item_id:"/produtos", servico_id:"/servicos", grupo_id:"/grupos-produtos", fornecedor_id:"/fornecedores", tag_id:"/produtos/tags", situacao_id:"/situacoes-pedido", canal_id:"/canais-venda", motivo_perda_id:"/motivos-perda", motivo_perda_estoque_id:"/motivos-perda-estoque", transportadora_id:"/transportadoras", plano_conta_id:"/financeiro/plano-contas", conta_bancaria_id:"/financeiro/contas-bancarias"};
      // DUP-124: formas e centros vêm do cache de `lib/listas-apoio.ts` (mesma chave dos ganchos `useFormas`/`useCentros`).
      const compartilhadas: Record<string, () => Promise<unknown>> = {
        forma_id: () => qc.fetchQuery({ queryKey: QK_FORMAS, queryFn: listarFormas, staleTime: STALE_LISTAS_APOIO }),
        centro_custo_id: () => qc.fetchQuery({ queryKey: QK_CENTROS, queryFn: listarCentros, staleTime: STALE_LISTAS_APOIO }),
      };
      const carregadores: Record<string, () => Promise<unknown>> = { ...compartilhadas };
      for (const [id, url] of Object.entries(fontes)) carregadores[id] = () => api.call(api.client.GET(url as never, { params: {query:{per_page:500}} } as never)) as Promise<unknown>;
      const out: Record<string, {value:string;label:string}[]> = {};
      let falha: unknown = null; // ROB-77: a fonte que falhou (menos o 403, que sempre foi opção vazia) vira o aviso «Tentar de novo»
      await Promise.all(Object.entries(carregadores).filter(([id]) => info.filtros.some((f) => f.id === id) && (id === "tag_id" || info.grupo === "vendas" || info.grupo === "financeiro")).map(async ([id, carregar]) => {
        try {
          const res = await carregar();
          const lista = Array.isArray(res) ? res : (res as {items?:unknown[]})?.items ?? [];
          out[id] = (lista as {id:string;nome:string;etapa?:string;codigo?:string;nivel?:number}[]).filter(x=>(id !== "situacao_id" || x.etapa === (info.id === "orcamentos" ? "orcamento" : "venda")) && (id !== "plano_conta_id" || info.id === "plano-de-contas" || x.nivel === 3)).map(x=>({value:x.id,label:id === "plano_conta_id" ? `${x.codigo} ${x.nome}` : x.nome}));
        } catch (e) { out[id] = []; if (!ehSemPermissao(e)) falha ??= e; }
      }));
      return { opcoes: out, falha };
    }, staleTime: 60_000,
  });
  // a consulta termina bem mesmo quando uma fonte falha (as demais seguem); `falha` a mostra como erro de opções, com a mesma «Tentar de novo»
  // `data: undefined` de propósito: `ErroOpcoes` só avisa sem dado em cache, e aqui a consulta termina com dado (`opcoes`) mesmo com `falha`
  const opcoesDasFontes = { isError: fontes.isError || !!fontes.data?.falha, data: undefined, error: fontes.error ?? fontes.data?.falha, refetch: fontes.refetch };

  const consulta = useMemo(() => {
    const q: Record<string, string | number> = { colunas: (info.id === "integridade-estoque" ? [...colunas, ...INTEGRIDADE_EXTRAS.filter((c) => !colunas.includes(c))] : colunas).join(","), sort: sort.campo, order: sort.ordem, page, per_page: perPage };
    for (const [k, v] of Object.entries(filtros)) if (v) q[k] = v;
    return q;
  }, [colunas, filtros, sort, page, perPage, info.id]);

  const rel = useQuery({
    queryKey: ["relatorios", info.id, consulta],
    queryFn: () => api.call(api.client.GET("/relatorios/{id}", { params: { path: { id: info.id }, query: consulta as never } })),
    enabled: gerado && colunas.length > 0,
    placeholderData: keepPreviousData,
    retry: false,
  });
  const r: Resultado | undefined = rel.data;
  const abas = r?.blocos ?? [];
  const blocoServidor = abas[0];
  // Integridade do estoque: tira as colunas de id da tabela e guarda, por linha, o que o «Gerar ajuste» precisa.
  const { bloco, acoesIntegridade } = useMemo(() => {
    if (info.id !== "integridade-estoque" || !blocoServidor) return { bloco: blocoServidor, acoesIntegridade: [] as { item: string; loja: string; ajuste: string }[] };
    const ix = (id: string) => blocoServidor.colunas.findIndex((c) => c.id === id);
    const [iItem, iLoja, iAj] = [ix("item_id"), ix("loja_id"), ix("ajuste")];
    const manter = blocoServidor.colunas.map((c, i) => (INTEGRIDADE_OCULTAS.includes(c.id) ? -1 : i)).filter((i) => i >= 0);
    return {
      bloco: { ...blocoServidor, colunas: manter.map((i) => blocoServidor.colunas[i]), linhas: blocoServidor.linhas.map((l) => manter.map((i) => l[i])) },
      acoesIntegridade: blocoServidor.linhas.map((l) => ({ item: l[iItem] ?? "", loja: l[iLoja] ?? "", ajuste: l[iAj] ?? "" })),
    };
  }, [info.id, blocoServidor]);
  const extra = aba > 0 ? abas[aba] : undefined;
  const paginas = Math.max(1, Math.ceil((r?.total ?? 0) / perPage));

  const gerar = () => {
    // «Ordenar por» da busca avançada vale como a coluna de ordenação (do maior para o menor)
    if (rascunho.ordenar_por) setSort({ campo: rascunho.ordenar_por, ordem: "desc" });
    setFiltros(Object.fromEntries(Object.entries(rascunho).filter(([, v]) => v)));
    setPage(1);
    setAba(0);
    setGerado(true);
  };
  const limpar = () => {
    const inicial = filtrosIniciais(info);
    setRascunho(inicial);
    setFiltros(inicial);
    setPage(1);
    if (!info.abre_gerado) setGerado(false);
  };
  const atalhos = info.id.startsWith("curva-abc") ? ATALHOS_ABC : ATALHOS;
  const periodo = (a: Atalho) => {
    const [de, ate] = a.faixa();
    const novo = { ...rascunho, de, ate };
    setRascunho(novo);
    setFiltros(Object.fromEntries(Object.entries(novo).filter(([, v]) => v)));
    setPage(1);
    setGerado(true);
  };
  const alternar = (colId: string) => {
    const marcada = colunas.includes(colId);
    if (marcada && colunas.length === 1) return toast("Mantenha ao menos uma coluna marcada.", "erro");
    // mantém a ordem do catálogo
    setColunas(info.colunas.filter((c) => (c.id === colId ? !marcada : colunas.includes(c.id))).map((c) => c.id));
  };
  const ordenar = (c: RelatorioColuna) => {
    if (!c.ordenavel) return;
    setSort((s) => (s.campo === c.id ? { campo: c.id, ordem: s.ordem === "asc" ? "desc" : "asc" } : { campo: c.id, ordem: "asc" }));
    setPage(1);
  };
  // o mesmo conteúdo na tela, no arquivo e na impressão (PRINT-02): colunas, ordem e filtros aplicados
  const parametros = () => {
    const params = new URLSearchParams({ colunas: colunas.join(","), sort: sort.campo, order: sort.ordem });
    for (const [k, v] of Object.entries(filtros)) if (v) params.set(k, v);
    return params;
  };
  const exportar = (formato: "xlsx" | "csv") => {
    const params = parametros();
    params.set("formato", formato);
    return baixar(`/relatorios/${info.id}/exportar?${params}`, { sucesso: "Arquivo exportado", falha: "Não foi possível exportar." });
  };
  // com motivo, aprovação ou identificação pedidos pela empresa, a impressão é autorizada antes
  const sair = () => {
    if (!r?.impressao_controlada) return window.print();
    void autorizarImpressao(`/relatorios/${info.id}/impressao?${parametros()}`, { pedir: `/relatorios/${info.id}/aprovacao?${parametros()}` });
  };
  const imprimir = () => {
    if (r && filtros.detalhado !== "nao" && r.total > (bloco?.linhas.length ?? 0)) toast(`Imprimindo as ${bloco?.linhas.length} linhas desta página. Aumente "Por página" para imprimir mais.`);
    // os grupos recolhidos não saem na impressão: abre todos e imprime no quadro seguinte
    if (r?.grupos.length) {
      setAbertos(new Set(r.grupos.map((_, i) => i)));
      setTimeout(sair, 50);
      return;
    }
    sair();
  };
  const botaoImprimir = (
    <button className="btn" onClick={imprimir} disabled={!r || ((bloco?.linhas.length ?? 0) === 0 && r.grupos.length === 0 && r.cartoes.length === 0)} data-testid="rel-imprimir">
      <Printer className="ic" />
      Imprimir
    </button>
  );
  const agrupar = (valor: string) => {
    setRascunho((x) => ({ ...x, agrupar: valor }));
    setFiltros((x) => ({ ...x, agrupar: valor }));
    setAbertos(new Set());
    setPage(1);
  };

  const pagamentos = r?.pagamentos;
  const campo = (f: RelatorioInfo["filtros"][number]) => {
    const v = rascunho[f.id] ?? "";
    const set = (x: string) => setRascunho({ ...rascunho, [f.id]: x });
    if (f.id === "loja_id") {
      return <Select value={v} onChange={(e) => set(e.target.value)} placeholder={me.data?.loja_atual?.nome ?? "Loja atual"} options={[{ value: "todas", label: "Todas as lojas" }, ...(me.data?.lojas ?? []).map((l) => ({ value: l.id, label: l.nome }))]} aria-label={f.rotulo} />;
    }
    if (fontes.data && f.id in fontes.data.opcoes) return <Select value={v} onChange={e=>set(e.target.value)} placeholder="Todos" options={fontes.data.opcoes[f.id]} aria-label={f.rotulo} data-testid={`filtro-${f.id}`} />;
    if (f.tipo === "escolha") return <Select value={v} onChange={(e) => set(e.target.value)} placeholder="Todos" options={(f.opcoes ?? []).map((o) => ({ value: o.valor, label: o.rotulo }))} aria-label={f.rotulo} data-testid={`filtro-${f.id}`} />;
    if ((f.tipo === "vendedor" || f.id === "vendedor_id")) return <SelectBusca value={v} onChange={(e) => set(e.target.value)} placeholder="Todos" options={(vendedores.data?.items ?? []).map((x) => ({ value: x.id, label: x.nome }))} aria-label={f.rotulo} data-testid={`filtro-${f.id}`} />;
    return <Input type={f.tipo === "data" ? "date" : "text"} value={v} onChange={(e) => set(e.target.value)} onKeyDown={(e) => e.key === "Enter" && gerar()} aria-label={f.rotulo} data-testid={`filtro-${f.id}`} />;
  };

  const aplicados = info.filtros.filter((f) => filtros[f.id]).map((f) => `${f.rotulo}: ${f.tipo === "data" ? dataBR(filtros[f.id]) : ((f.opcoes ?? []).find((o) => o.valor === filtros[f.id])?.rotulo ?? filtros[f.id])}`);
  const colunasEscolhidas = bloco?.colunas ?? [];
  const periodoAtual = filtros.de || filtros.ate ? `${filtros.de ? dataBR(filtros.de) : "…"} a ${filtros.ate ? dataBR(filtros.ate) : "…"}` : "Todo o período";

  return (
    <div className="rel-raiz">
      {exportacaoNode}
      {marca(r?.impressao_controlada)}
      <AgendarEnvio aberto={agendando} onFechar={() => setAgendando(false)} nomeSugerido={info.titulo}
        origem={{ tipo: "relatorio", relatorioId: info.id, filtros: Object.fromEntries(Object.entries(filtros).filter(([, v]) => v)), colunas, sort: sort.campo, ordem: sort.ordem, temPeriodo }} />
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            {/* MENU-62: os logs moram em Configurações no menu; os demais relatórios, em Relatórios */}
            {info.grupo === "logs" ? <Link to="/configuracoes">Configurações</Link> : <Link to="/relatorios">Relatórios</Link>} · <Link to="/relatorios/$grupo" params={{ grupo: info.grupo }}>{nomeGrupo(info.grupo)}</Link>
          </div>
          <h1>{info.titulo}</h1>
        </div>
      </div>

      <div className="rel-print-cab">
        <b>{info.titulo}</b>
        {me.data?.loja_atual?.nome} · gerado em {fmtDataHoraSeg(new Date())}
        {aplicados.length > 0 && <div>Filtros: {aplicados.join(" · ")}</div>}
      </div>

      <div className="toolbar reveal rel-noprint">
        {/* contas bancárias não tem barra própria: o botão aparece só quando a empresa controla a saída (é o único jeito de imprimir) */}
        {info.id === "contas-bancarias" && r?.impressao_controlada && botaoImprimir}
        {info.id !== "contas-bancarias" && <><ColunasMenu
          colunas={info.colunas.filter((c) => !(info.id === "integridade-estoque" && INTEGRIDADE_OCULTAS.includes(c.id))).map((c) => ({ id: c.id, rotulo: c.titulo }))}
          visiveis={colunas}
          aoAlternar={(id) => alternar(id)}
          cabecalho="Selecione o que aparece na tela, na impressão e no arquivo."
          rotulo="Gerenciar colunas"
          variante="botao"
          testId="rel-colunas"
          moldura={{ className: "rel-colunas", testId: "rel-colunas-painel" }}
          linha={{ className: null }}
          alinhar="left"
          testIdColuna={(id) => `coluna-${id}`}
        />
        {botaoImprimir}
        <Popover
          trigger={({ toggle, ref, open }) => (
            <button ref={ref} className="btn" onClick={toggle} aria-expanded={open} disabled={baixando || ((!r || r.total === 0) && !ehProblema(rel.error, "aprovacao_necessaria"))} data-testid="rel-exportar">
              <FileXls className="ic" />
              Exportar
            </button>
          )}
        >
          {(close) => (
            <>
              <button className="it rel-it" onClick={() => (close(), exportar("xlsx"))} data-testid="rel-exportar-xlsx">
                <FileXls className="ic" />
                Planilha (.xlsx)
              </button>
              <button className="it rel-it" onClick={() => (close(), exportar("csv"))} data-testid="rel-exportar-csv">
                <FileXls className="ic" />
                CSV
              </button>
            </>
          )}
        </Popover>
        <button className="btn" onClick={() => setAgendando(true)} data-testid="rel-agendar">
          <CalendarCheck className="ic" />
          Agendar envio
        </button>
        {info.id === "estoque-parado" && can("marketing.promocoes.editar") && (
          <Link to="/marketing/promocoes" className="btn" data-testid="rel-fazer-promocao">
            <Megaphone className="ic" />
            Fazer promoção
          </Link>
        )}
        </>}
        {info.filtros.find((f) => f.id === "agrupar")?.opcoes?.some((o) => o.valor === "venda") && (
          <button
            className="btn"
            onClick={() => agrupar(filtros.agrupar === "venda" ? "cliente" : "venda")}
            title={filtros.agrupar === "venda" ? "Agrupado por venda. Clique para agrupar por cliente." : "Agrupado por cliente. Clique para agrupar por venda."}
            data-testid="rel-agrupar"
          >
            {filtros.agrupar === "venda" ? <Rows className="ic" /> : <UsersThree className="ic" />}
            {filtros.agrupar === "venda" ? "Por venda" : "Por cliente"}
          </button>
        )}
        <div className="rel-dir">
          {temPeriodo && (
            <Popover
              align="right"
              trigger={({ toggle, ref, open }) => (
                <button ref={ref} className="btn" onClick={toggle} aria-expanded={open} data-testid="rel-periodo">
                  <CalendarBlank className="ic" />
                  {periodoAtual}
                </button>
              )}
            >
              {(close) => (
                <>
                  {atalhos.map((a) => (
                    <button key={a.rotulo} className="it rel-it" onClick={() => (periodo(a), close())}>
                      {a.rotulo}
                    </button>
                  ))}
                  <button className="it rel-it" onClick={() => (setAvancada(true), close())}>
                    Selecione o período
                  </button>
                </>
              )}
            </Popover>
          )}
          <button className="btn" aria-pressed={avancada} onClick={() => setAvancada((v) => !v)} data-testid="rel-busca">
            <Funnel className="ic" />
            Busca avançada
          </button>
        </div>
      </div>

      {avancada && (
        <div className="rel-busca reveal rel-noprint" data-testid="rel-busca-painel">
          <p>Preencha apenas os filtros desejados e clique em Gerar.</p>
          <div className="fgrid">
            {info.filtros.map((f) => (
              <Field key={f.id} label={f.rotulo}>
                {campo(f)}
              </Field>
            ))}
          </div>
          <ErroOpcoes q={vendedores} oque="os vendedores" />
          <ErroOpcoes q={opcoesDasFontes} oque="as opções dos filtros" />
          <div className="acts">
            <button className="btn" onClick={limpar} data-testid="rel-limpar">
              Limpar
            </button>
            <button className="btn primary" onClick={gerar} data-testid="rel-gerar">
              Gerar
            </button>
          </div>
        </div>
      )}

      {!gerado ? (
        <Empty icon={<Funnel className="ic" />} title="Selecione os filtros e clique em Gerar" text="Abra a Busca avançada para preencher os filtros deste relatório." action={<button className="btn primary" onClick={() => setAvancada(true)}>Busca avançada</button>} />
      ) : rel.isError ? (
        <p role="alert">{msgErroLeitura(rel.error, "Não foi possível gerar o relatório.")}</p>
      ) : rel.isLoading || !r || !bloco ? (
        <Spinner />
      ) : (
        <div className="reveal">
          {r.cartoes.length > 0 && (
            <div className="rel-cartoes" data-testid="rel-cartoes">
              {r.cartoes.map((c) => (
                <div key={c.rotulo} className={c.percentual ? "com-anel" : undefined}>
                  <div>
                    <small>{c.rotulo}</small>
                    <b className={["num", c.tipo === "dinheiro" ? negativoVermelho(c.valor, info.grupo === "financeiro") : undefined].filter(Boolean).join(" ")}>{valorCartao(c)}</b>
                    {c.detalhe && <span>{c.detalhe}</span>}
                  </div>
                  {c.percentual && <AnelPorcento pct={Number(c.percentual)} className="rel-anel" testid="rel-anel" />}
                </div>
              ))}
            </div>
          )}
          {r.aviso && <p className="rel-aviso" role="status" data-testid="rel-aviso">{r.aviso}</p>}
          {pagamentos && pagamentos.length > 0 && <><h2>Formas de pagamento</h2><div className="rel-cartoes">{pagamentos.map((p, i) => <div key={i}><small>{p.rotulo}</small><b>{brl(p.valor)}</b></div>)}</div></>}
          {r?.impostos && r.impostos.length > 0 && <><h2>Impostos</h2><small className="rel-nota">Soma dos impostos destacados nas notas do período</small><div className="rel-cartoes" data-testid="rel-impostos">{r.impostos.map((p, i) => <div key={i}><small>{p.rotulo}</small><b>{brl(p.valor)}</b></div>)}</div></>}
          {info.id === "vendas" && <h2>Vendas do período</h2>}
          {info.id.startsWith("aging-a-") && abas.length === 3 && <AgingGrafico lado={info.id === "aging-a-pagar" ? "pagar" : "receber"} faixas={abas[1]} ranking={abas[2]} />}
          {abas.length > 1 && filtros.detalhado !== "nao" && (
            <div className="rel-noprint" data-testid="rel-abas">
              <Tabs items={abas.map((b, i) => ({ value: String(i), label: b.titulo }))} value={String(aba)} onChange={(v) => setAba(Number(v))} />
            </div>
          )}
          {r.grafico && (
            <div className="rel-noprint" data-testid="rel-vistas">
              <Tabs items={[{ value: "tabela", label: "Tabela" }, { value: "grafico", label: "Gráfico" }]} value={vista} onChange={(v) => setVista(v as "tabela" | "grafico")} />
            </div>
          )}
          {r.grafico && vista === "grafico" ? (
            <Pareto g={r.grafico} />
          ) : info.id === "contas-bancarias" ? <GraficoContas linhas={bloco.linhas} /> : filtros.detalhado === "nao" ? null : extra && info.id.startsWith("aging-a-") && aba === 2 ? (
            <AgingRanking lado={info.id === "aging-a-pagar" ? "pagar" : "receber"} bloco={extra} />
          ) : extra ? (
            <div className="table-wrap">
              <table aria-label={extra.titulo} className="rel-tabela" data-testid="rel-tabela-extra">
                <thead>
                  <tr>
                    {extra.colunas.map((c) => (
                      <th key={c.id} className={c.tipo === "dinheiro" || c.tipo === "numero" ? "r" : ""}>
                        {c.titulo}
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {extra.linhas.map((l, i) => (
                    <tr key={i}>
                      {extra.colunas.map((c, j) => (
                        <td key={c.id} data-label={c.titulo} className={c.tipo === "dinheiro" || c.tipo === "numero" ? "r num" : ""}>
                          <Celula col={c} v={l[j]} vermelho={info.grupo === "financeiro"} />
                        </td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          ) : r.total === 0 ? (
            <Empty icon={<MagnifyingGlass className="ic" />} title="Nenhum resultado para estes filtros" text="Altere o período ou ajuste os filtros da busca avançada." action={<button className="btn" onClick={limpar}>Limpar busca</button>} />
          ) : (
            <>
              <div className="rel-bloco-h">
                <span data-testid="rel-total">{r.grupos.length > 0 ? (r.total === 1 ? "1 grupo" : `${numeroAte(r.total, 3)} grupos`) : r.total === 1 ? "1 resultado" : `${numeroAte(r.total, 3)} resultados`}</span>
                <span className="rel-noprint rel-opcoes">
                  {r.grupos.length === 0 && (
                  <label className="rel-so-mobile">
                    Ordenar por{" "}
                    <select value={sort.campo} onChange={(e) => (setSort({ campo: e.target.value, ordem: "asc" }), setPage(1))} aria-label="Ordenar por" data-testid="rel-ordenar">
                      {colunasEscolhidas.filter((c) => c.ordenavel).map((c) => (
                        <option key={c.id} value={c.id}>
                          {c.titulo}
                        </option>
                      ))}
                    </select>
                    <button className="btn" onClick={() => setSort((x) => ({ ...x, ordem: x.ordem === "asc" ? "desc" : "asc" }))} aria-label={sort.ordem === "asc" ? "Ordem crescente" : "Ordem decrescente"}>
                      {sort.ordem === "asc" ? <CaretUp className="ic" /> : <CaretDown className="ic" />}
                    </button>
                  </label>
                  )}
                  {r.grupos.length > 0 && (
                    <button className="btn" onClick={() => setAbertos(abertos.size === r.grupos.length ? new Set() : new Set(r.grupos.map((_, i) => i)))} data-testid="rel-expandir">
                      {abertos.size === r.grupos.length ? "Recolher tudo" : "Expandir tudo"}
                    </button>
                  )}
                  <label>
                    Por página{" "}
                    <select value={perPage} onChange={(e) => (setPerPage(Number(e.target.value)), setPage(1))} aria-label="Por página" data-testid="rel-por-pagina">
                      {[25, 50, 100, 500].map((n) => (
                        <option key={n} value={n}>
                          {n}
                        </option>
                      ))}
                    </select>
                  </label>
                </span>
              </div>
              {r.grupos.length > 0 ? (
                <div className="rel-grupos" data-testid="rel-grupos">
                  {r.grupos.map((g, i) => (
                    <details
                      key={`${g.titulo}-${i}`}
                      className="rel-grupo-item"
                      open={abertos.has(i)}
                      onToggle={(e) => {
                        const aberto = (e.currentTarget as HTMLDetailsElement).open;
                        setAbertos((a) => {
                          if (a.has(i) === aberto) return a;
                          const n = new Set(a);
                          if (aberto) n.add(i);
                          else n.delete(i);
                          return n;
                        });
                      }}
                      data-testid="rel-grupo"
                    >
                      <summary>
                        <span className="tit">
                          <b>{g.titulo}</b>
                          {g.subtitulo && <small>{g.subtitulo}</small>}
                        </span>
                        <span className="res num">
                          {g.itens} {g.itens === 1 ? "item" : "itens"} · {g.quantidade} un · {brl(g.total)}
                        </span>
                      </summary>
                      <div className="table-wrap">
                        <table aria-label={`${info.titulo}: ${g.titulo}`} className="rel-tabela">
                          <thead>
                            <tr>
                              {colunasEscolhidas.map((c) => (
                                <th key={c.id} className={c.tipo === "dinheiro" || c.tipo === "numero" ? "r" : ""}>
                                  {c.titulo}
                                </th>
                              ))}
                            </tr>
                          </thead>
                          <tbody>
                            {g.linhas.map((l, k) => (
                              <tr key={k}>
                                {colunasEscolhidas.map((c, j) => (
                                  <td key={c.id} data-label={c.titulo} className={c.tipo === "dinheiro" || c.tipo === "numero" ? "r num" : ""}>
                                    {c.id === bloco.coluna_produto ? <CelulaProduto foto={g.fotos?.[k] || null}><Celula col={c} v={l[j]} /></CelulaProduto> : <Celula col={c} v={l[j]} vermelho={info.grupo === "financeiro"} />}
                                  </td>
                                ))}
                              </tr>
                            ))}
                          </tbody>
                        </table>
                      </div>
                    </details>
                  ))}
                </div>
              ) : (
              <div className="table-wrap">
                <table aria-label={info.titulo} className="rel-tabela" data-testid="rel-tabela">
                  <thead>
                    <tr>
                      {colunasEscolhidas.map((c) => (
                        <ThOrdenavel key={c.id} className={c.tipo === "dinheiro" || c.tipo === "numero" ? "r" : ""} ordenavel={!!c.ordenavel} ordem={sort.campo === c.id ? sort.ordem : null} onOrdenar={() => ordenar(c)}>{c.titulo}</ThOrdenavel>
                      ))}
                      {info.id === "integridade-estoque" && <th className="rel-noprint">Ação</th>}
                    </tr>
                  </thead>
                  <tbody>
                    {bloco.linhas.filter(l => info.id !== "plano-de-contas" || ![...recolhidas].some(c => l[colunasEscolhidas.findIndex(x=>x.id==="classificacao")]?.startsWith(c+"."))).map((l, i) => (
                      <tr key={i}>
                        {colunasEscolhidas.map((c, j) => (
                          <td key={c.id} data-label={c.titulo} className={c.tipo === "dinheiro" || c.tipo === "numero" ? "r num" : ""}>
                            {info.id === "plano-de-contas" && c.id === "plano" && colunasEscolhidas.some(x=>x.id==="classificacao") ? (()=>{
                              const codigo = l[colunasEscolhidas.findIndex(x => x.id === "classificacao")];
                              const grupo = bloco.grupos_recolhiveis?.includes(codigo);
                              return grupo ? <button className="btn rel-arvore" style={{minHeight:44}} aria-expanded={!recolhidas.has(codigo)} onClick={()=>setRecolhidas(old=>{const next=new Set(old);if(next.has(codigo))next.delete(codigo);else next.add(codigo);return next;})}>{recolhidas.has(codigo)?"▶":"▼"} {l[j]}</button>:<span style={{whiteSpace:"pre-wrap"}}>{l[j]}</span>;})() : c.id === bloco.coluna_produto ? <CelulaProduto foto={bloco.fotos?.[i] || null}><Celula col={c} v={l[j]} /></CelulaProduto> : <Celula col={c} v={l[j]} vermelho={info.grupo === "financeiro"} />}
                          </td>
                        ))}
                        {info.id === "integridade-estoque" && (
                          <td data-label="Ação" className="rel-noprint">
                            <GerarAjusteIntegridade a={acoesIntegridade[i]} lojaAtual={me.data?.loja_atual?.id} podeAjustar={can("estoque.ajustes.criar")} />
                          </td>
                        )}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              )}
              <div className="pager rel-noprint">
                <span>
                  Página {page} de {paginas}
                </span>
                <div className="btns">
                  <BotoesPagina pagina={page} total={r?.total} tamanho={perPage} paginar={setPage} rotulos={["Página anterior", "Próxima página"]} />
                </div>
              </div>
            </>
          )}
        </div>
      )}
    </div>
  );
}

/** Barras divergentes com legenda acessível ao mouse, teclado e toque. */
/** EST-03: abre o formulário de ajuste de estoque já preenchido com a diferença; nada grava até a pessoa confirmar. */
function GerarAjusteIntegridade({ a, lojaAtual, podeAjustar }: { a?: { item: string; loja: string; ajuste: string }; lojaAtual?: string; podeAjustar: boolean }) {
  const qtd = Number(a?.ajuste ?? "");
  if (!a || !a.item || !a.ajuste || !qtd) return <span className="vazio">------</span>;
  if (!podeAjustar) return <span className="vazio">Sem permissão</span>;
  if (a.loja !== lojaAtual) return <small>Selecione esta loja para ajustar</small>;
  // O roteador grava em JSON o texto que parece número ("94" vira %2294%22) e o formulário lê a URL crua: inteiros vão como número
  // (94 → qtd=94, 1 → integridade=1); decimal com vírgula não parece número e vai como texto.
  const abs = Math.abs(qtd);
  const q = { item: a.item, tipo: qtd > 0 ? "entrada" : "saida", qtd: Number.isInteger(abs) ? abs : virgula(String(abs)), obs: "Correção de integridade: saldo ajustado à soma dos movimentos", integridade: 1 };
  return <Link to="/estoque/ajustes/novo" search={q as never} className="btn" style={{ minHeight: 44 }} data-testid="gerar-ajuste">Gerar ajuste</Link>;
}

function GraficoContas({linhas}: {linhas: string[][]}) {
 const [ocultas,setOcultas]=useState<Set<number>>(new Set());
 const max=Math.max(1,...linhas.map(l=>Math.abs(Number(l[1]))));
 return <div data-testid="rel-grafico-contas"><div style={{display:"flex",gap:12,height:260,alignItems:"stretch",borderBottom:"1px solid var(--border)"}} role="img" aria-label="Saldo por conta bancária">
 <div style={{display:"flex",flexDirection:"column",justifyContent:"space-between",fontSize:12}} aria-hidden="true"><span>{numeroAte(max/1000, 3)} mil</span><span>0</span><span>−{numeroAte(max/1000, 3)} mil</span></div>
 {linhas.map((l,i)=><div key={i} style={{flex:1,minWidth:0,position:"relative",opacity:ocultas.has(i)?0:1}}><div style={{position:"absolute",top:"50%",width:"100%",borderTop:"1px solid currentColor"}}/><div title={`${l[0]}: ${brl(l[1])}`} style={{position:"absolute",left:"20%",width:"60%",height:`${Math.abs(Number(l[1]))/max*45}%`,[Number(l[1])<0?"top":"bottom"]:"50%",background:Number(l[1])<0?"var(--danger, #c24141)":"var(--accent, #31846b)"}}/></div>)}
 </div><div style={{display:"flex",flexWrap:"wrap",gap:8,marginTop:12}}>{linhas.map((l,i)=><button key={i} className="btn" style={{minHeight:44,maxWidth:"100%",whiteSpace:"normal"}} aria-pressed={!ocultas.has(i)} onClick={()=>setOcultas(old=>{const next=new Set(old);if(next.has(i))next.delete(i);else next.add(i);return next;})}>{l[0]} ({brl(l[1])})</button>)}</div></div>;
}
