// Regras, consultas e formatação compartilhadas da tela genérica de relatório (computador/tablet e celular).
import type { Schemas } from "@nitrous/api-client";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useMemo } from "react";
import { fmtDiaISO, hojeISO, intervaloDaSemana, intervaloDoMes, mesISO } from "../../lib/datas";
import { ehSemPermissao } from "../../lib/erro";
import { useEstadoDaTela } from "../../lib/estado-da-tela";
import { brl } from "../../lib/format";
import { listarCentros, listarFormas, QK_CENTROS, QK_FORMAS, STALE_LISTAS_APOIO, useFuncionarios } from "../../lib/listas-apoio";
import { numeroAte, virgula } from "../../lib/numeros";
import { usePrefLocal } from "../../lib/prefs-local";
import { api, useCan, useMe } from "../../lib/session";
import { dataIsoValida } from "../../lib/validacao";
import { useToast } from "../../ui/ui";
import { useExportacao } from "../../ui/useExportacao";
import type { RelatorioColuna, RelatorioInfo } from "./comum";

export type ResultadoRelatorio = Schemas["RelatorioResultado"];
export type CartaoRelatorio = Schemas["RelatorioCartao"];
export type FiltrosRelatorio = Record<string, string>;

/** EST-03: colunas que a tela sempre pede ao servidor para o botão «Gerar ajuste» e nunca mostra. */
export const INTEGRIDADE_EXTRAS = ["item_id", "loja_id", "ajuste"];
export const INTEGRIDADE_OCULTAS = ["item_id", "loja_id"];

const chaveColunas = (id: string) => `nitrous.relatorio.colunas.${id}`;

/** Colunas que o usuário escolheu, guardadas no navegador (sem migration). Só vale id que ainda existe. */
export const colunasPadrao = (r: RelatorioInfo) => r.colunas.filter((c) => c.padrao).map((c) => c.id);
export const colunasValidas = (r: RelatorioInfo) => (v: unknown): v is string[] =>
  Array.isArray(v) && r.colunas.some((c) => v.includes(c.id));
export const soExistentes = (r: RelatorioInfo, salvo: string[]) => r.colunas.filter((c) => salvo.includes(c.id)).map((c) => c.id);

export const dataBR = (s: string) => (dataIsoValida(s) ? fmtDiaISO(s) : s);

export type AtalhoPeriodo = { rotulo: string; faixa: () => [string, string] };
const par = ({ de, ate }: { de: string; ate: string }): [string, string] => [de, ate];
const mes = (desloc: number) => par(intervaloDoMes(desloc));
const ultimosMeses = (n: number): [string, string] => [intervaloDoMes(-(n - 1)).de, intervaloDoMes(0).ate];

export const ATALHOS: AtalhoPeriodo[] = [
  { rotulo: "Hoje", faixa: () => [hojeISO(), hojeISO()] },
  { rotulo: "Esta semana", faixa: () => par(intervaloDaSemana(1)) },
  { rotulo: "Mês passado", faixa: () => mes(-1) },
  { rotulo: "Este mês", faixa: () => mes(0) },
  { rotulo: "Próximo mês", faixa: () => mes(1) },
];

// A Curva ABC tem atalhos próprios: o período vai de mês a mês e cobre no máximo 12 meses.
export const ATALHOS_ABC: AtalhoPeriodo[] = [
  { rotulo: "Mês passado", faixa: () => mes(-1) },
  { rotulo: "Este mês", faixa: () => mes(0) },
  { rotulo: "Últimos 6 meses", faixa: () => ultimosMeses(6) },
  { rotulo: "Últimos 12 meses", faixa: () => ultimosMeses(12) },
];

/** Filtros que já vêm preenchidos: nos relatórios de vendas e financeiros, o mês atual e as caixas da referência que o relatório tem. */
export function filtrosIniciais(info: RelatorioInfo): FiltrosRelatorio {
  if (info.id === "aniversariantes") return { mes: String(Number(mesISO().slice(5))) };
  if (info.id === "contas-bancarias") return { ate: hojeISO() };
  if (info.grupo !== "vendas" && info.grupo !== "financeiro" && info.grupo !== "logs" && info.grupo !== "fiscal") return {};
  const tem = (id: string) => info.filtros.some((f) => f.id === id);
  // o aging não tem período: conta os dias até a data-base (hoje)
  const f: FiltrosRelatorio = tem("de") ? { de: mes(0)[0], ate: mes(0)[1] } : {};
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

export const valorCartao = (c: CartaoRelatorio) => (c.tipo === "dinheiro" ? brl(c.valor) : c.valor);

// valor negativo em relatório financeiro (a pagar, saídas) sai vermelho; nos demais relatórios não muda
export const negativoVermelho = (valor: string, vermelho: boolean) => (vermelho && valor.startsWith("-") ? "rel-neg" : undefined);

// Classe da Curva ABC: A verde, B amarelo, C vermelho.
export const SELO_CLASSE: Record<string, string> = { A: "s-ok", B: "s-wait", C: "s-cancel" };

// Selos de valor fixo: segmentos do RFM e situação de «Quem deve comprar».
export const SELO_VALOR: Record<string, Record<string, string>> = {
  segmento: { "Campeões": "s-ok", "Fiéis": "s-ok", Promissores: "s-novo", "Em risco": "s-vencer", Hibernando: "s-wait", Perdidos: "s-atraso" },
  situacao: { Atrasado: "s-atraso", "Chega em breve": "s-vencer" },
};

// Colunas de variação percentual sobre o período de comparação (Comparar lojas).
export const COLUNAS_VARIACAO = new Set(["var_receita", "var_sobra"]);

export function Celula({ col, v, vermelho = false }: { col: RelatorioColuna; v: string; vermelho?: boolean }) {
  if (v === "") return <span className="vazio">------</span>;
  if (col.id === "classe") return <span className={`status ${SELO_CLASSE[v] ?? "s-draft"}`} data-testid="rel-classe">{v}</span>;
  if (col.id === "porcentagem" || col.id === "pct_acumulada" || ["margem", "markup", "margem_venda"].includes(col.id)) return <>{virgula(v)}%</>;
  if (COLUNAS_VARIACAO.has(col.id)) return <span className={v.startsWith("-") ? "rel-neg" : undefined}>{v.startsWith("-") ? "" : "+"}{virgula(v)}%</span>;
  if (col.id === "alerta") return <>{v.split(" · ").map((a) => <span key={a} className={`status ${a === "Prejuízo" ? "s-cancel" : a === "Sem custo" ? "s-wait" : "s-draft"}`} style={{ marginRight: 4 }}>{a}</span>)}</>;
  if (col.tipo === "dinheiro") return <span className={negativoVermelho(v, vermelho || col.id === "sobra")}>{brl(v)}</span>;
  if (col.id === "aviso") return <span className="status s-wait" data-testid="rel-sem-custo">{v}</span>;
  if (col.tipo === "selo") return <span className={`status ${SELO_VALOR[col.id]?.[v] ?? "s-draft"}`} data-testid={`rel-selo-${col.id}`}>{v}</span>;
  if (col.tipo === "numero" && col.id.startsWith("extra_") && Number.isFinite(Number(v))) return <>{numeroAte(Number(v), 20)}</>;
  return <>{col.tipo === "data" ? dataBR(v) : v}</>;
}

/** EST-03: abre o formulário de ajuste de estoque já preenchido com a diferença; nada grava até a pessoa confirmar. */
export function GerarAjusteIntegridade({ a, lojaAtual, podeAjustar }: { a?: { item: string; loja: string; ajuste: string }; lojaAtual?: string; podeAjustar: boolean }) {
  const qtd = Number(a?.ajuste ?? "");
  if (!a || !a.item || !a.ajuste || !qtd) return <span className="vazio">------</span>;
  if (!podeAjustar) return <span className="vazio">Sem permissão</span>;
  if (a.loja !== lojaAtual) return <small>Selecione esta loja para ajustar</small>;
  const abs = Math.abs(qtd);
  const q = { item: a.item, tipo: qtd > 0 ? "entrada" : "saida", qtd: Number.isInteger(abs) ? abs : virgula(String(abs)), obs: "Correção de integridade: saldo ajustado à soma dos movimentos", integridade: 1 };
  return <Link to="/estoque/ajustes/novo" search={q as never} className="btn" style={{ minHeight: 44 }} data-testid="gerar-ajuste">Gerar ajuste</Link>;
}

/** Conta quantos filtros aplicados diferem do padrão inicial do relatório. */
export function contarFiltrosAtivos(info: RelatorioInfo, filtros: FiltrosRelatorio): number {
  const base = filtrosIniciais(info);
  let n = 0;
  for (const f of info.filtros) {
    if (f.id === "de" || f.id === "ate") continue;
    const atual = filtros[f.id] ?? "";
    const padrao = base[f.id] ?? "";
    if (atual && atual !== padrao) n++;
  }
  return n;
}

/** Hook único da tela genérica de relatório: estado sobrevive à troca de largura/rotação (`useEstadoDaTela`). */
export function useRelatorio(info: RelatorioInfo) {
  const toast = useToast();
  const { baixar, baixando, node: exportacaoNode, imprimir: autorizarImpressao, marca } = useExportacao();
  const can = useCan();
  const me = useMe();
  const [guardadas, setColunas] = usePrefLocal<string[]>(chaveColunas(info.id), colunasPadrao(info), colunasValidas(info));
  const colunas = useMemo(() => (info.id === "contas-bancarias" ? ["conta", "saldo"] : soExistentes(info, guardadas)), [info, guardadas]);

  const k = `rel:${info.id}`;
  const [rascunho, setRascunho] = useEstadoDaTela<FiltrosRelatorio>(`${k}:rascunho`, () => filtrosIniciais(info));
  const [filtros, setFiltros] = useEstadoDaTela<FiltrosRelatorio>(`${k}:filtros`, () => filtrosIniciais(info));
  const [abertosArr, setAbertosArr] = useEstadoDaTela<number[]>(`${k}:abertos`, []);
  const abertos = useMemo(() => new Set(abertosArr), [abertosArr]);
  const setAbertos = (prox: Set<number> | ((atual: Set<number>) => Set<number>)) => {
    setAbertosArr((atual) => {
      const s = new Set(atual);
      const res = typeof prox === "function" ? prox(s) : prox;
      return [...res];
    });
  };
  const [agendando, setAgendando] = useEstadoDaTela(`${k}:agendando`, false);
  const [gerado, setGerado] = useEstadoDaTela(`${k}:gerado`, info.abre_gerado);
  const [avancada, setAvancada] = useEstadoDaTela(`${k}:avancada`, false);
  const [aba, setAba] = useEstadoDaTela(`${k}:aba`, 0);
  const [vista, setVista] = useEstadoDaTela<"tabela" | "grafico">(`${k}:vista`, "tabela");
  const [recolhidasArr, setRecolhidasArr] = useEstadoDaTela<string[]>(`${k}:recolhidas`, []);
  const recolhidas = useMemo(() => new Set(recolhidasArr), [recolhidasArr]);
  const setRecolhidas = (prox: Set<string> | ((atual: Set<string>) => Set<string>)) => {
    setRecolhidasArr((atual) => {
      const s = new Set(atual);
      const res = typeof prox === "function" ? prox(s) : prox;
      return [...res];
    });
  };
  const [page, setPage] = useEstadoDaTela(`${k}:page`, 1);
  const [perPage, setPerPage] = useEstadoDaTela(`${k}:perPage`, 25);
  const [sort, setSort] = useEstadoDaTela<{ campo: string; ordem: "asc" | "desc" }>(`${k}:sort`, () => ({
    campo: info.ordem_padrao,
    ordem: info.ordem_desc ? "desc" : "asc",
  }));

  const temPeriodo = info.filtros.some((f) => f.id === "de") && info.filtros.some((f) => f.id === "ate");
  // erro-silencioso: as duas vistas da tela mostram a falha desta consulta (ErroApoio, ErroOpcoes ou ErroCarregar)
  const vendedores = useFuncionarios({ enabled: info.filtros.some((f) => f.tipo === "vendedor" || f.id === "vendedor_id") && can("cadastros.funcionarios.ver") });

  const qc = useQueryClient();
  const fontes = useQuery({
    queryKey: ["relatorio-vendas-filtros", info.id],
    enabled: (info.grupo === "vendas" || info.grupo === "financeiro" || info.filtros.some((f) => f.id === "tag_id")) && avancada,
    queryFn: async () => {
      const fontesUrl: Record<string, string> = {
        cliente_id: "/clientes",
        item_id: "/produtos",
        servico_id: "/servicos",
        grupo_id: "/grupos-produtos",
        fornecedor_id: "/fornecedores",
        tag_id: "/produtos/tags",
        situacao_id: "/situacoes-pedido",
        canal_id: "/canais-venda",
        motivo_perda_id: "/motivos-perda",
        motivo_perda_estoque_id: "/motivos-perda-estoque",
        transportadora_id: "/transportadoras",
        plano_conta_id: "/financeiro/plano-contas",
        conta_bancaria_id: "/financeiro/contas-bancarias",
      };
      const compartilhadas: Record<string, () => Promise<unknown>> = {
        forma_id: () => qc.fetchQuery({ queryKey: QK_FORMAS, queryFn: listarFormas, staleTime: STALE_LISTAS_APOIO }),
        centro_custo_id: () => qc.fetchQuery({ queryKey: QK_CENTROS, queryFn: listarCentros, staleTime: STALE_LISTAS_APOIO }),
      };
      const carregadores: Record<string, () => Promise<unknown>> = { ...compartilhadas };
      for (const [id, url] of Object.entries(fontesUrl)) {
        carregadores[id] = () => api.call(api.client.GET(url as never, { params: { query: { per_page: 500 } } } as never)) as Promise<unknown>;
      }
      const out: Record<string, { value: string; label: string }[]> = {};
      let falha: unknown = null;
      await Promise.all(
        Object.entries(carregadores)
          .filter(([id]) => info.filtros.some((f) => f.id === id) && (id === "tag_id" || info.grupo === "vendas" || info.grupo === "financeiro"))
          .map(async ([id, carregar]) => {
            try {
              const res = await carregar();
              const lista = Array.isArray(res) ? res : (res as { items?: unknown[] })?.items ?? [];
              out[id] = (lista as { id: string; nome: string; etapa?: string; codigo?: string; nivel?: number }[])
                .filter(
                  (x) =>
                    (id !== "situacao_id" || x.etapa === (info.id === "orcamentos" ? "orcamento" : "venda")) &&
                    (id !== "plano_conta_id" || info.id === "plano-de-contas" || x.nivel === 3),
                )
                .map((x) => ({ value: x.id, label: id === "plano_conta_id" ? `${x.codigo} ${x.nome}` : x.nome }));
            } catch (e) {
              out[id] = [];
              if (!ehSemPermissao(e)) falha ??= e;
            }
          }),
      );
      return { opcoes: out, falha };
    },
    staleTime: 60_000,
  });
  const opcoesDasFontes = { isError: fontes.isError || !!fontes.data?.falha, data: undefined, error: fontes.error ?? fontes.data?.falha, refetch: fontes.refetch };

  const consulta = useMemo(() => {
    const q: Record<string, string | number> = {
      colunas: (info.id === "integridade-estoque" ? [...colunas, ...INTEGRIDADE_EXTRAS.filter((c) => !colunas.includes(c))] : colunas).join(","),
      sort: sort.campo,
      order: sort.ordem,
      page,
      per_page: perPage,
    };
    for (const [kFiltro, v] of Object.entries(filtros)) if (v) q[kFiltro] = v;
    return q;
  }, [colunas, filtros, sort, page, perPage, info.id]);

  // erro-silencioso: as duas vistas da tela mostram a falha desta consulta (ErroApoio, ErroOpcoes ou ErroCarregar)
  const rel = useQuery({
    queryKey: ["relatorios", info.id, consulta],
    queryFn: () => api.call(api.client.GET("/relatorios/{id}", { params: { path: { id: info.id }, query: consulta as never } })),
    enabled: gerado && colunas.length > 0,
    placeholderData: keepPreviousData,
    retry: false,
  });
  const r: ResultadoRelatorio | undefined = rel.data;
  const abas = r?.blocos ?? [];
  const blocoServidor = abas[0];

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
  const periodo = (a: AtalhoPeriodo) => {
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
    setColunas(info.colunas.filter((c) => (c.id === colId ? !marcada : colunas.includes(c.id))).map((c) => c.id));
  };
  const ordenar = (c: RelatorioColuna) => {
    if (!c.ordenavel) return;
    setSort((s) => (s.campo === c.id ? { campo: c.id, ordem: s.ordem === "asc" ? "desc" : "asc" } : { campo: c.id, ordem: "asc" }));
    setPage(1);
  };
  const parametros = () => {
    const params = new URLSearchParams({ colunas: colunas.join(","), sort: sort.campo, order: sort.ordem });
    for (const [kFiltro, v] of Object.entries(filtros)) if (v) params.set(kFiltro, v);
    return params;
  };
  const exportar = (formato: "xlsx" | "csv") => {
    const params = parametros();
    params.set("formato", formato);
    return baixar(`/relatorios/${info.id}/exportar?${params}`, { sucesso: "Arquivo exportado", falha: "Não foi possível exportar." });
  };
  const sair = () => {
    if (!r?.impressao_controlada) return window.print();
    void autorizarImpressao(`/relatorios/${info.id}/impressao?${parametros()}`, { pedir: `/relatorios/${info.id}/aprovacao?${parametros()}` });
  };
  const imprimir = () => {
    if (r && filtros.detalhado !== "nao" && r.total > (bloco?.linhas.length ?? 0)) {
      toast(`Imprimindo as ${bloco?.linhas.length} linhas desta página. Aumente "Por página" para imprimir mais.`);
    }
    if (r?.grupos.length) {
      setAbertos(new Set(r.grupos.map((_, i) => i)));
      setTimeout(sair, 50);
      return;
    }
    sair();
  };
  const agrupar = (valor: string) => {
    setRascunho((x) => ({ ...x, agrupar: valor }));
    setFiltros((x) => ({ ...x, agrupar: valor }));
    setAbertos(new Set());
    setPage(1);
  };

  const aplicados = info.filtros
    .filter((f) => filtros[f.id])
    .map((f) => `${f.rotulo}: ${f.tipo === "data" ? dataBR(filtros[f.id]) : ((f.opcoes ?? []).find((o) => o.valor === filtros[f.id])?.rotulo ?? filtros[f.id])}`);
  const colunasEscolhidas = bloco?.colunas ?? [];
  const periodoAtual = filtros.de || filtros.ate ? `${filtros.de ? dataBR(filtros.de) : "…"} a ${filtros.ate ? dataBR(filtros.ate) : "…"}` : "Todo o período";
  const filtrosAtivos = contarFiltrosAtivos(info, filtros);

  return {
    can,
    me,
    baixando,
    exportacaoNode,
    marca,
    colunas,
    rascunho,
    setRascunho,
    filtros,
    abertos,
    setAbertos,
    agendando,
    setAgendando,
    gerado,
    avancada,
    setAvancada,
    aba,
    setAba,
    vista,
    setVista,
    recolhidas,
    setRecolhidas,
    page,
    setPage,
    perPage,
    setPerPage,
    sort,
    setSort,
    temPeriodo,
    vendedores,
    fontes,
    opcoesDasFontes,
    rel,
    r,
    abas,
    bloco,
    acoesIntegridade,
    extra,
    paginas,
    gerar,
    limpar,
    atalhos,
    periodo,
    alternar,
    ordenar,
    exportar,
    imprimir,
    agrupar,
    aplicados,
    colunasEscolhidas,
    periodoAtual,
    filtrosAtivos,
  };
}
