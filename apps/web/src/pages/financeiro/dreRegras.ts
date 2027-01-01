// Regras, cálculos e estado compartilhados da DRE gerencial entre computador e celular (CEL-14B, regra 8).
import type { Schemas } from "@nitrous/api-client";
import { useQuery } from "@tanstack/react-query";
import { useMemo } from "react";
import { salvarCsv } from "../../lib/csv";
import { NOMES_MES, capitalizar, intervaloDoMes } from "../../lib/datas";
import { useEstadoDaTela, useReiniciarNaTela } from "../../lib/estado-da-tela";
import { doEndereco } from "../../lib/filtro-endereco";
import { useCentros } from "../../lib/listas-apoio";
import { virgula } from "../../lib/numeros";
import { api, useMe } from "../../lib/session";
import type { CelulaDRE, FiltrosDRE } from "./DreLancamentos";

export type BuscaDRE = {
  loja: string;
  buscarPor: "movimentacao" | "competencia";
  de: string;
  ate: string;
  situacao: string;
  centro: string;
  categoria: string;
  transf: boolean;
};

export const MESES_DRE = NOMES_MES.map(capitalizar);
export const mesDoPeriodoDre = (deslocar: number) => intervaloDoMes(deslocar).de.slice(0, 7); // «AAAA-MM» em Brasília
export const rotuloMesDre = (k: string) => `${MESES_DRE[Number(k.slice(5)) - 1].slice(0, 3).toLowerCase()} ${k.slice(0, 4)}`;
export const rotuloPeriodoDre = (de: string, ate: string) => (de === ate ? rotuloMesDre(de) : `${rotuloMesDre(de)} - ${rotuloMesDre(ate)}`);

const MES_RE = /^\d{4}-\d{2}$/;

export function buscaDrePadrao(): BuscaDRE {
  return { loja: "", buscarPor: "movimentacao", de: mesDoPeriodoDre(-2), ate: mesDoPeriodoDre(0), situacao: "", centro: "", categoria: "", transf: true };
}

export function exportarDreCsv(dre: Schemas["DRE"]) {
  const linhas = [["Categoria", ...dre.meses.map((m) => m.rotulo), "Total"]];
  for (const l of dre.linhas) linhas.push([(l.nivel === 2 ? "    " : "") + l.nome, ...l.valores.map(virgula), virgula(l.total)]);
  if (dre.fora_dre_total !== "0.00") linhas.push(["Fora da DRE", ...dre.fora_dre.map(virgula), virgula(dre.fora_dre_total)]);
  salvarCsv(linhas, `dre-gerencial-${dre.de.slice(0, 7)}-a-${dre.ate.slice(0, 7)}.csv`);
}

export type GrupoDRE = { grupo: Schemas["DRELinha"]; filhas: Schemas["DRELinha"][] };

export function agruparLinhasDre(linhas: readonly Schemas["DRELinha"][]): GrupoDRE[] {
  const out: GrupoDRE[] = [];
  for (const l of linhas) {
    if (l.nivel === 1) out.push({ grupo: l, filhas: [] });
    else out[out.length - 1]?.filhas.push(l);
  }
  return out;
}

/** Indicadores do topo da DRE (margem líquida e variação/resultado), a partir dos mesmos números da tabela. */
export function resumoDre(dre: Schemas["DRE"] | undefined, indiceMes: number | null) {
  if (!dre) return null;
  const grupos = agruparLinhasDre(dre.linhas);
  const receita = grupos.find((g) => g.grupo.tipo === "receita")?.grupo;
  const totalizadores = grupos.filter((g) => g.grupo.tipo === "totalizador").map((g) => g.grupo);
  const lucro = totalizadores[totalizadores.length - 1];
  const ler = (l: Schemas["DRELinha"] | undefined, idx: number | null) => Number(idx === null ? (l?.total ?? 0) : (l?.valores[idx] ?? 0));

  const recAtual = ler(receita, indiceMes);
  const lucAtual = ler(lucro, indiceMes);
  const margemAtual = recAtual > 0 ? (lucAtual / recAtual) * 100 : null;

  // Comparativo apenas quando um mês específico está selecionado (nunca mistura o período inteiro com um único mês)
  const meses = dre.meses;
  let variacaoValor: number | null = null;
  let variacaoPct: number | null = null;
  let rotuloAtual = "";
  let rotuloAnterior = "";
  let margemAnterior: number | null = null;

  const idxRef = indiceMes;
  if (idxRef !== null && idxRef > 0 && lucro) {
    const atualMes = ler(lucro, idxRef);
    const antMes = ler(lucro, idxRef - 1);
    const recAnt = ler(receita, idxRef - 1);
    rotuloAtual = meses[idxRef]?.rotulo ?? "";
    rotuloAnterior = meses[idxRef - 1]?.rotulo ?? "";
    margemAnterior = recAnt > 0 ? (antMes / recAnt) * 100 : null;
    variacaoValor = atualMes - antMes;
    variacaoPct = Math.abs(antMes) > 0 ? ((atualMes - antMes) / Math.abs(antMes)) * 100 : null;
  }

  return {
    receitaBase: recAtual,
    lucroAtual: lucAtual,
    lucroNome: lucro?.nome ?? "Resultado líquido",
    margemAtual,
    margemAnterior,
    variacaoValor,
    variacaoPct,
    rotuloAtual,
    rotuloAnterior,
  };
}

export function contarFiltrosDre(b: BuscaDRE): number {
  let n = 0;
  if (b.loja) n++;
  if (b.buscarPor !== "movimentacao") n++;
  if (b.situacao) n++;
  if (b.centro) n++;
  if (b.categoria) n++;
  if (!b.transf) n++;
  return n;
}

export function useDreGerencial(opcoes: { carregarApoio: boolean }) {
  const me = useMe();
  const [busca, setBusca] = useEstadoDaTela<BuscaDRE>("dre:busca", buscaDrePadrao);
  const [rascunho, setRascunho] = useEstadoDaTela<BuscaDRE>("dre:rascunho", buscaDrePadrao);
  const [avancada, setAvancada] = useEstadoDaTela("dre:avancada", false);
  const [abertosLista, setAbertosLista] = useEstadoDaTela<string[]>("dre:abertos", []);
  const [celulaAberta, setCelulaAberta] = useEstadoDaTela<CelulaDRE | null>("dre:celula", null);

  const searchAtual = typeof location !== "undefined" ? location.search : "";
  useReiniciarNaTela("dre:endereco", searchAtual, () => {
    if (!searchAtual) return;
    const de = doEndereco("de", searchAtual).slice(0, 7);
    const ate = doEndereco("ate", searchAtual).slice(0, 7);
    const loja = doEndereco("loja", searchAtual);
    if (!MES_RE.test(de) && !MES_RE.test(ate) && loja !== "todas") return;
    setBusca((atual) => {
      const novo: BuscaDRE = {
        ...atual,
        ...(MES_RE.test(de) ? { de } : {}),
        ...(MES_RE.test(ate) ? { ate } : {}),
        ...(loja === "todas" ? { loja: "todas" } : {}),
      };
      setRascunho(novo);
      return novo;
    });
  });

  const apoioHabilitado = opcoes.carregarApoio || avancada;
  // erro-silencioso: erro exibido via ErroApoio em Dre.tsx e celular/DreCelular.tsx
  const centros = useCentros({ enabled: apoioHabilitado });
  // erro-silencioso: erro exibido via ErroApoio em Dre.tsx e celular/DreCelular.tsx
  const categorias = useQuery({
    queryKey: ["fin-categorias"],
    queryFn: () => api.call(api.client.GET("/financeiro/categorias-dre")),
    staleTime: 60_000,
    enabled: apoioHabilitado,
  });

  const filtros: FiltrosDRE = {
    loja_id: busca.loja || undefined,
    buscar_por: busca.buscarPor,
    de: busca.de,
    ate: busca.ate,
    situacao: busca.situacao as FiltrosDRE["situacao"],
    centro_custo_id: busca.centro || undefined,
    categoria_id: busca.categoria || undefined,
    exibir_transferencias: busca.transf,
  };

  // erro-silencioso: erro exibido via ErroCarregar em Dre.tsx e celular/DreCelular.tsx
  const dre = useQuery({
    queryKey: ["fin-dre", busca],
    queryFn: () => api.call(api.client.GET("/financeiro/dre", { params: { query: filtros } })),
  });

  const aplicar = (b: BuscaDRE) => {
    setBusca(b);
    setRascunho(b);
  };

  const periodoRapido = (deslocar: number) => {
    const k = mesDoPeriodoDre(deslocar);
    aplicar({ ...busca, de: k, ate: k });
  };

  const grupos = useMemo(() => agruparLinhasDre(dre.data?.linhas ?? []), [dre.data]);
  const abertos = useMemo(() => new Set(abertosLista), [abertosLista]);
  const idsComFilhas = useMemo(() => grupos.filter((g) => g.filhas.length > 0).map((g) => g.grupo.id ?? ""), [grupos]);
  const todosAbertos = idsComFilhas.length > 0 && idsComFilhas.every((id) => abertos.has(id));

  const alternar = (id: string) =>
    setAbertosLista((lista) => (lista.includes(id) ? lista.filter((x) => x !== id) : [...lista, id]));

  const alternarTodos = () => setAbertosLista(todosAbertos ? [] : idsComFilhas);

  const catGrupos = (categorias.data ?? []).filter((c) => !c.parent_id && c.tipo !== "totalizador");
  const loja = busca.loja === "todas" ? "Todas as lojas" : (me.data?.loja_atual?.nome ?? "Loja atual");

  return {
    me,
    centros,
    categorias,
    catGrupos,
    busca,
    rascunho,
    setRascunho,
    avancada,
    setAvancada,
    filtros,
    dre,
    falhou: dre.isError,
    celulaAberta,
    setCelulaAberta,
    aplicar,
    periodoRapido,
    grupos,
    abertos,
    idsComFilhas,
    todosAbertos,
    alternar,
    alternarTodos,
    loja,
    filtrosAtivos: contarFiltrosDre(busca),
  };
}
