// Regras, cálculos e estado compartilhados do Fluxo de caixa entre computador e celular (CEL-14B, regra 8).
import type { Schemas } from "@nitrous/api-client";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { salvarCsv } from "../../lib/csv";
import { useEstadoDaTela, useReiniciarNaTela } from "../../lib/estado-da-tela";
import { doEndereco, periodoDoEndereco } from "../../lib/filtro-endereco";
import { useCentros } from "../../lib/listas-apoio";
import { virgula } from "../../lib/numeros";
import { api, useMe } from "../../lib/session";
import { useAbasTeclado } from "../../ui/useAbasTeclado";
import { dataBRd, periodoDoMes, useFinContas, useFinPlano, type Periodo } from "./comum";

export type AbaFluxo = "saldo" | "resumo" | "diario" | "estatisticas" | "demonstrativo";
export const ABAS_FLUXO: { value: AbaFluxo; label: string }[] = [
  { value: "saldo", label: "Saldo" },
  { value: "resumo", label: "Resumo" },
  { value: "diario", label: "Diário" },
  { value: "estatisticas", label: "Estatísticas" },
  { value: "demonstrativo", label: "Demonstrativo" },
];
export type FiltrosFluxo = { loja: string; conta: string; centro: string; plano: string };
export const SEM_FILTRO_FLUXO: FiltrosFluxo = { loja: "", conta: "", centro: "", plano: "" };
export type ItemFluxo = Schemas["LancamentoResumo"];

export const numFluxo = (v: string | number) => Number(v);
export const pctFluxo = (parte: number, total: number) => (total > 0 ? Math.round((parte / total) * 100) : 0); // guarda-arred: % inteiro, não é dinheiro

/** Valores redondos para as linhas de grade do eixo Y. */
export function escalaYFluxo(min: number, max: number, n = 4) {
  if (max === min) max = min + 1;
  const passo = (max - min) / n;
  return Array.from({ length: n + 1 }, (_, i) => min + passo * i);
}

/** Ponto de menor saldo previsto no período (exibido no destaque de alerta do celular). */
export function menorSaldoDosDias(dias: readonly Schemas["FluxoDia"][]): { data: string; valor: number } | null {
  if (dias.length === 0) return null;
  let menor = { data: dias[0].data, valor: numFluxo(dias[0].saldo) };
  for (let i = 1; i < dias.length; i++) {
    const v = numFluxo(dias[i].saldo);
    if (v < menor.valor) menor = { data: dias[i].data, valor: v };
  }
  return menor;
}

/** Agrupa os lançamentos por data de vencimento na ordem cronológica. */
export function agruparFluxoPorDia(d: Schemas["FluxoCaixa"]) {
  const porDia = new Map<string, ItemFluxo[]>();
  for (const l of d.itens) {
    const atual = porDia.get(l.vencimento);
    if (atual) atual.push(l);
    else porDia.set(l.vencimento, [l]);
  }
  const saldoDoDia = new Map(d.dias.map((x) => [x.data, x.saldo]));
  const datas = [...porDia.keys()].sort();
  return datas.map((data) => {
    const itens = porDia.get(data) ?? [];
    const liquido = itens.reduce((s, l) => s + (l.tipo === "receber" ? numFluxo(l.valor) : -numFluxo(l.valor)), 0);
    return { data, itens, liquido, saldoFim: saldoDoDia.get(data) ?? "0" };
  });
}

/** Exporta o relatório atual do fluxo de caixa em CSV. */
export function exportarFluxoCsv(d: Schemas["FluxoCaixa"], aba: AbaFluxo) {
  let linhas: string[][];
  if (aba === "estatisticas") {
    linhas = [["Mês", "Recebimentos", "Pagamentos", "Saldo"], ...d.meses.map((m) => [m.rotulo, virgula(m.recebimentos), virgula(m.pagamentos), virgula(m.saldo)])];
    linhas.push(["Média mensal", "", "", virgula(d.media_mensal)]);
  } else if (aba === "demonstrativo") {
    linhas = [["Classificação", "Plano de contas", "Valor"], ...d.demonstrativo.map((l) => [l.codigo, l.nome, virgula(l.valor)])];
    linhas.push(["", "Resultado do período", virgula(d.demonstrativo_total)]);
  } else {
    linhas = [
      ["Data", "Tipo", "Lançamento", "Entidade", "Plano de contas", "Centro de custo", "Loja", "Situação", "Valor"],
      ...d.itens.map((l) => [
        dataBRd(l.vencimento),
        l.tipo === "receber" ? "Recebimento" : "Pagamento",
        l.descricao,
        l.entidade_nome,
        l.plano_conta_nome,
        l.centro_custo_nome,
        l.loja_nome,
        l.situacao_nome,
        virgula(l.tipo === "receber" ? l.valor : `-${l.valor}`),
      ]),
    ];
  }
  salvarCsv(linhas, `fluxo-de-caixa-${aba}-${d.de}-a-${d.ate}.csv`);
}

function abaDoEndereco(busca: string): AbaFluxo | null {
  const r = doEndereco("relatorio", busca);
  return ABAS_FLUXO.some((a) => a.value === r) ? (r as AbaFluxo) : null;
}

export function useFluxoCaixa(opcoes: { carregarApoio: boolean; carregarDiario?: boolean }) {
  const me = useMe();
  const [aba, setAbaEstado] = useEstadoDaTela<AbaFluxo>("fluxo:aba", () => abaDoEndereco(typeof location !== "undefined" ? location.search : "") ?? "saldo");
  const abas = useAbasTeclado(ABAS_FLUXO.map((a) => a.value), aba);
  const [periodo, setPeriodo] = useEstadoDaTela<Periodo>("fluxo:periodo", () => periodoDoEndereco() ?? periodoDoMes());
  const [anterior, setAnterior] = useEstadoDaTela("fluxo:anterior", false);
  const [filtros, setFiltros] = useEstadoDaTela<FiltrosFluxo>("fluxo:filtros", () => ({
    ...SEM_FILTRO_FLUXO,
    loja: doEndereco("loja") === "todas" ? "todas" : "",
  }));
  const [avancada, setAvancada] = useEstadoDaTela("fluxo:avancada", false);

  const searchAtual = typeof location !== "undefined" ? location.search : "";
  const urlDe = doEndereco("de", searchAtual);
  const urlAte = doEndereco("ate", searchAtual);
  const urlLoja = doEndereco("loja", searchAtual);
  const urlRelatorio = doEndereco("relatorio", searchAtual);

  // Reinicia período e loja apenas quando de/ate/loja mudam no endereço; trocar de aba (relatorio=) não desfaz o período nem a loja
  useReiniciarNaTela("fluxo:endereco-filtros", [urlDe, urlAte, urlLoja], () => {
    if (!urlDe && !urlAte && !urlLoja) return;
    const p = periodoDoEndereco(searchAtual);
    if (p) setPeriodo(p);
    if (urlLoja === "todas") setFiltros((atual) => ({ ...atual, loja: "todas" }));
  });

  useReiniciarNaTela("fluxo:endereco-aba", urlRelatorio, () => {
    if (!urlRelatorio) return;
    const a = abaDoEndereco(searchAtual);
    if (a) setAbaEstado(a);
  });

  const apoioHabilitado = opcoes.carregarApoio || avancada;
  // erro-silencioso: erro exibido via ErroApoio em FluxoCaixa.tsx e celular/FluxoCaixaCelular.tsx
  const contas = useFinContas({ enabled: apoioHabilitado });
  // erro-silencioso: erro exibido via ErroApoio em FluxoCaixa.tsx e celular/FluxoCaixaCelular.tsx
  const centros = useCentros({ enabled: apoioHabilitado });
  // erro-silencioso: erro exibido via ErroApoio em FluxoCaixa.tsx e celular/FluxoCaixaCelular.tsx
  const plano = useFinPlano({ enabled: apoioHabilitado });

  const setAba = (a: AbaFluxo) => {
    setAbaEstado(a);
    const u = new URL(location.href);
    u.searchParams.set("relatorio", a);
    history.replaceState(history.state, "", u);
  };

  // erro-silencioso: erro exibido via ErroCarregar em FluxoCaixa.tsx e celular/FluxoCaixaCelular.tsx
  const fx = useQuery({
    queryKey: ["fin-fluxo", aba, periodo.de, periodo.ate, anterior, filtros],
    placeholderData: keepPreviousData,
    queryFn: () =>
      api.call(
        api.client.GET("/financeiro/fluxo-de-caixa", {
          params: {
            query: {
              relatorio: aba,
              de: periodo.de,
              ate: periodo.ate,
              incluir_saldo_anterior: anterior,
              loja_id: filtros.loja || undefined,
              conta_bancaria_id: filtros.conta || undefined,
              centro_custo_id: filtros.centro || undefined,
              plano_conta_id: filtros.plano || undefined,
            },
          },
        }),
      ),
  });

  const precisaDiario = Boolean(opcoes.carregarDiario) && aba !== "diario";
  // erro-silencioso: apoio do gráfico e do alerta de menor saldo no celular (fx já exibe ErroCarregar em FluxoCaixaCelular.tsx)
  const fxDiario = useQuery({
    queryKey: ["fin-fluxo", "diario", periodo.de, periodo.ate, anterior, filtros],
    placeholderData: keepPreviousData,
    enabled: precisaDiario,
    queryFn: () =>
      api.call(
        api.client.GET("/financeiro/fluxo-de-caixa", {
          params: {
            query: {
              relatorio: "diario",
              de: periodo.de,
              ate: periodo.ate,
              incluir_saldo_anterior: anterior,
              loja_id: filtros.loja || undefined,
              conta_bancaria_id: filtros.conta || undefined,
              centro_custo_id: filtros.centro || undefined,
              plano_conta_id: filtros.plano || undefined,
            },
          },
        }),
      ),
  });

  const dias = aba === "diario" ? (fx.data?.dias ?? []) : (fxDiario.data?.dias ?? fx.data?.dias ?? []);
  const filtrosAtivos = Object.values(filtros).filter(Boolean).length;

  return {
    me,
    contas,
    centros,
    plano,
    aba,
    setAba,
    abas,
    periodo,
    setPeriodo,
    anterior,
    setAnterior,
    filtros,
    setFiltros,
    avancada,
    setAvancada,
    fx,
    falhou: fx.isError,
    d: fx.data,
    dias,
    filtrando: filtrosAtivos > 0,
    filtrosAtivos,
  };
}
