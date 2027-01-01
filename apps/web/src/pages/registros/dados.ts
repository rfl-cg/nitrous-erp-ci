// REG-05: os dados da central de registros da empresa, comuns à vista do computador e à do celular. Os filtros e a página
// moram no endereço (sobrevivem a recarregar e ao «voltar»); o registro aberto também, para o «voltar» fechá-lo.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useNavigate, useRouter, useRouterState } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import type { Schemas } from "@nitrous/api-client";
import { useDebouncedValor } from "../../lib/debounce";
import { fmtDiaISO, hojeISO, somaDias } from "../../lib/datas";
import { inteiro } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";

export type Registro = Schemas["RegistroCentral"];
export type Detalhe = Schemas["DetalheRegistro"];

export const PERM_LISTA = "config.seguranca|config.registros.ver";
export const PERM_DETALHE = "config.registros.ver";

export const POR_PAGINA = 50;
/** A API mostra até 5.000 registros (page × per_page). */
const PAGINA_MAXIMA = 5000 / POR_PAGINA;
export const DIAS_MAXIMOS = 31;

export const PERIODOS = [
  { valor: "hoje", rotulo: "Hoje" },
  { valor: "7d", rotulo: "7 dias" },
  { valor: "30d", rotulo: "30 dias" },
  { valor: "intervalo", rotulo: "Intervalo" },
] as const;
export type PeriodoValor = (typeof PERIODOS)[number]["valor"];
const PERIODO_PADRAO: PeriodoValor = "7d";

export const TIPOS = [
  { value: "alteracoes", label: "Alterações" },
  { value: "acessos", label: "Acessos" },
  { value: "integracoes", label: "Integrações" },
];
export const GRAVIDADES = [
  { value: "erro", label: "Erro" },
  { value: "aviso", label: "Aviso" },
  { value: "info", label: "Informação" },
];
// os mesmos nomes do servidor (registros/rotulos.go), sem a área do console
export const AREAS = [
  ["vendas", "Vendas e entregas"], ["cadastros", "Cadastros e produtos"], ["estoque", "Estoque"], ["compras", "Compras"],
  ["financeiro", "Financeiro e bancos"], ["fiscal", "Fiscal"], ["integracoes", "Vendas online e integrações"],
  ["mensagens", "WhatsApp, e-mail e Telegram"], ["ia", "Inteligência artificial"], ["seguranca", "Segurança e permissões"],
  ["tarefas", "Tarefas e filas"], ["outros", "Outros"],
].map(([value, label]) => ({ value, label }));

const NOME_FONTE: Record<string, string> = { alteracoes: "Alterações", acessos: "Acessos", integracoes: "Integrações", banco: "Avisos do banco", notas: "Notas fiscais" };

export type Filtros = { periodo: PeriodoValor; de: string; ate: string; area: string; tipo: string; gravidade: string; q: string };
export const FILTROS_PADRAO: Filtros = { periodo: PERIODO_PADRAO, de: "", ate: "", area: "", tipo: "", gravidade: "", q: "" };

type Endereco = Partial<Filtros> & { pagina?: number | string; corte?: string; registro?: string };

const DIA = /^\d{4}-\d{2}-\d{2}$/;
const um = (v: unknown, validos: readonly { value: string }[]) => (validos.some((x) => x.value === v) ? (v as string) : "");

/** Lê o endereço; o que vier errado vale como não informado. */
function lerEndereco(s: Endereco) {
  const periodo = PERIODOS.some((p) => p.valor === s.periodo) ? (s.periodo as PeriodoValor) : PERIODO_PADRAO;
  const dia = (v: unknown) => (typeof v === "string" && DIA.test(v) ? v : "");
  const filtros: Filtros = {
    periodo,
    de: periodo === "intervalo" ? dia(s.de) : "",
    ate: periodo === "intervalo" ? dia(s.ate) : "",
    area: um(s.area, AREAS),
    tipo: um(s.tipo, TIPOS),
    gravidade: um(s.gravidade, GRAVIDADES),
    q: s.q === undefined ? "" : String(s.q).slice(0, 100),
  };
  const pagina = Math.min(PAGINA_MAXIMA, Math.max(1, Math.trunc(Number(s.pagina)) || 1));
  return { filtros, pagina, corte: pagina > 1 && typeof s.corte === "string" ? s.corte : "", registro: typeof s.registro === "string" ? s.registro : "" };
}

/** Os dias do período, ou o motivo de não consultar. */
export function diasDoPeriodo(f: Filtros, hoje = hojeISO()): { de: string; ate: string; aviso?: string } {
  if (f.periodo !== "intervalo") return { de: f.periodo === "hoje" ? hoje : somaDias(hoje, f.periodo === "7d" ? -6 : -29), ate: hoje };
  const { de, ate } = f;
  if (!de || !ate) return { de, ate, aviso: "Informe a data inicial e a data final." };
  if (de > ate) return { de, ate, aviso: "A data final deve ser igual ou posterior à inicial." };
  if (somaDias(de, DIAS_MAXIMOS - 1) < ate) return { de, ate, aviso: "O período máximo é de 31 dias." };
  return { de, ate };
}

export const rotuloPeriodo = (f: Filtros) =>
  f.periodo !== "intervalo" ? PERIODOS.find((p) => p.valor === f.periodo)!.rotulo : f.de && f.ate ? `${fmtDiaISO(f.de)} a ${fmtDiaISO(f.ate)}` : "Intervalo";

export const filtrosAlterados = (f: Filtros) => (Object.keys(FILTROS_PADRAO) as (keyof Filtros)[]).some((k) => f[k] !== FILTROS_PADRAO[k]);
/** Quantos filtros da folha (fora a busca) estão valendo. */
export const filtrosNaFolha = (f: Filtros) => [f.periodo !== PERIODO_PADRAO, f.area, f.tipo, f.gravidade].filter(Boolean).length;

export function useRegistros() {
  const nav = useNavigate();
  const router = useRouter();
  // só no celular o registro aberto é um passo do histórico; na gaveta do computador e do tablet o «voltar» é da própria folha
  const celular = useModoUI() === "celular";
  const podeLogs = useCan()("relatorios.logs.ver");
  const podeDetalhe = useCan()(PERM_DETALHE);
  const busca = useRouterState({ select: (s) => s.location.search as Endereco });
  const { filtros, pagina, corte, registro } = lerEndereco(busca);
  const dias = diasDoPeriodo(filtros);

  // só o que difere do padrão vai para o endereço
  const ir = (f: Filtros, outros: { pagina?: number; corte?: string; registro?: string }, substituir: boolean) => {
    const s: Record<string, string | number> = {};
    for (const k of Object.keys(f) as (keyof Filtros)[]) if (f[k] !== FILTROS_PADRAO[k]) s[k] = f[k];
    if (outros.pagina && outros.pagina > 1) {
      s.pagina = outros.pagina;
      if (outros.corte) s.corte = outros.corte;
    }
    if (outros.registro) s.registro = outros.registro;
    void nav({ to: "/configuracoes/registros", search: s as never, replace: substituir });
  };

  // o período que termina hoje não manda «ate»: a primeira página vai até agora e as seguintes usam o mesmo instante
  const consulta = {
    de: dias.de,
    ate: corte || (dias.ate === hojeISO() ? "" : dias.ate),
    area: filtros.area,
    tipo: filtros.tipo as "" | "alteracoes" | "acessos" | "integracoes",
    gravidade: filtros.gravidade as "" | "erro" | "aviso" | "info",
    q: filtros.q.trim(),
    page: pagina,
    per_page: POR_PAGINA,
  };
  const lista = useQuery({
    queryKey: ["registros-empresa", consulta],
    queryFn: ({ signal }) => api.call(api.client.GET("/registros", { params: { query: consulta }, signal })),
    enabled: !dias.aviso,
    placeholderData: keepPreviousData,
  });

  const dados = dias.aviso ? undefined : lista.data;
  const falhas = (dados?.fontes ?? []).filter((f) => !f.disponivel && f.fonte !== "tecnicos").map((f) => NOME_FONTE[f.fonte] ?? "Outra origem");
  const total = dados?.total ?? 0;
  const temProxima = !!dados && dados.items?.length === POR_PAGINA && pagina < PAGINA_MAXIMA && (!dados.total_exato || pagina * POR_PAGINA < total);
  const textoTotal = !dados
    ? ""
    : lista.isPlaceholderData
      ? "Atualizando…"
    : !dados.total_exato && total >= 5000 && !falhas.length
      ? "Mais de 5.000 registros"
      : `${dados.total_exato ? "" : "Pelo menos "}${inteiro(total)} ${total === 1 ? "registro" : "registros"}`;

  return {
    podeLogs,
    podeDetalhe,
    filtros,
    pagina,
    registro,
    avisoPeriodo: dias.aviso,
    lista,
    /** A consulta falhou: a vista mostra o erro, nunca a lista vazia. */
    falhou: lista.isError,
    itens: (dados?.items ?? []) as Registro[],
    /** Há dados para mostrar (a consulta respondeu). */
    respondeu: !!dados,
    falhas,
    textoTotal,
    temProxima,
    /** Troca de filtro volta à primeira página. */
    filtrar: (parte: Partial<Filtros>) => ir({ ...filtros, ...parte }, {}, true),
    limpar: () => ir(FILTROS_PADRAO, {}, true),
    irPagina: (p: number) => ir(filtros, { pagina: p, corte: corte || (dias.ate === hojeISO() ? dados?.ate : "") }, false),
    abrir: (r: Registro) => ir(filtros, { pagina, corte, registro: `${r.fonte}:${r.id}` }, !celular),
    fechar: () => (celular && router.history.canGoBack() ? router.history.back() : ir(filtros, { pagina, corte }, true)),
  };
}
export type Registros = ReturnType<typeof useRegistros>;

/** O texto da busca acompanha a digitação; o endereço (e a consulta) só muda quando ela para. */
export function useCampoDeBusca(q: string, gravar: (v: string) => void) {
  const [texto, setTexto] = useState(q);
  const gravado = useRef(q);
  const parado = useDebouncedValor(texto, 300);
  useEffect(() => {
    if (parado === gravado.current) return;
    gravado.current = parado;
    gravar(parado);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- só o texto parado grava
  }, [parado]);
  // o endereço mudou por fora («Limpar filtros», «voltar»): o campo acompanha
  useEffect(() => {
    if (q === gravado.current) return;
    gravado.current = q;
    setTexto(q);
  }, [q]);
  return [texto, setTexto] as const;
}

export const quemFez = (r: Registro) => r.usuario || r.agente || "Não informado";
export const nomeGravidade = (g: string) => GRAVIDADES.find((x) => x.value === g)?.label ?? "Informação";
// «ok» do servidor é só «sem erro nem recusa»: aguardando ou sem resposta também chega assim, e não é «concluído»
export const SITUACAO: Record<string, string> = { recusado: "Recusado", erro: "Com erro" };

const FONTES = ["alteracoes", "acessos", "integracoes", "banco", "notas"] as const;

/** O registro pedido no endereço (`fonte:id`), do servidor quando a pessoa pode ver o detalhe. */
export function useDetalhe(registro: string, podeDetalhe: boolean, naLista: Registro[]) {
  const [fonte, id = ""] = registro.split(":");
  const valido = (FONTES as readonly string[]).includes(fonte) && /^[0-9a-f-]{36}$/i.test(id);
  const q = useQuery({
    queryKey: ["registro-empresa", fonte, id],
    queryFn: ({ signal }) => api.call(api.client.GET("/registros/{fonte}/{id}", { params: { path: { fonte: fonte as (typeof FONTES)[number], id } }, signal })),
    enabled: valido && podeDetalhe,
  });
  // a linha aberta fica guardada: um filtro que termina de carregar depois do clique não some com o registro
  const achado = naLista.find((r) => r.fonte === fonte && r.id === id);
  const [guardado, setGuardado] = useState(achado);
  if (achado && achado !== guardado) setGuardado(achado);
  const daLista = achado ?? (guardado?.fonte === fonte && guardado.id === id ? guardado : undefined);
  return { consulta: q, falhou: q.isError, valido, detalhe: q.data as Detalhe | undefined, registro: (q.data as Registro | undefined) ?? daLista };
}
