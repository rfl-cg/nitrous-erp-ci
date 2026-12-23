// Datas e horas que as telas mostram. Fica fora de lib/format.ts para que o código só vá no JS inicial de quem o usa
// (format.ts delega aqui em dataBR e dataHoraBR). Cada helper devolve exatamente o texto que as telas montavam sozinhas
// com toLocaleDateString, toLocaleTimeString, toLocaleString e Intl.DateTimeFormat (DUP-04).
//
// Duas regras que valem para todos:
// - `tz` é opcional. Sem ele, o fuso é o do navegador (como as telas faziam); com ele (ex.: "America/Sao_Paulo"),
//   é o fuso pedido. Passar `undefined` equivale a não passar.
// - A entrada pode ser texto ISO, número (ms) ou Date. O helper NÃO reinterpreta o texto: quem chama decide como
//   montar o instante. «AAAA-MM-DD» sozinho vira meia-noite UTC (o dia pode voltar um no Brasil); por isso as telas
//   com data pura passam `` `${dia}T12:00:00` `` (meio-dia local) e continuam passando.

import { contagem } from "./plural.ts";

export type Instante = Date | string | number;
export const FUSO_BRASILIA = "America/Sao_Paulo";

const dt = (x: Instante) => (x instanceof Date ? x : new Date(x));

/** 03/12/2026 */
export const fmtData = (x: Instante, tz?: string) => dt(x).toLocaleDateString("pt-BR", { timeZone: tz });
/** 03/12/2026 14:30 */
export const fmtDataHora = (x: Instante, tz?: string) =>
  dt(x).toLocaleString("pt-BR", { day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit", timeZone: tz });
/** 03/12/2026 14:30:05 (a forma padrão do navegador, com segundos). */
export const fmtDataHoraSeg = (x: Instante, tz?: string) => dt(x).toLocaleString("pt-BR", { timeZone: tz });
/** 03/12 14:30 */
export const fmtDiaHora = (x: Instante, tz?: string) =>
  dt(x).toLocaleString("pt-BR", { day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit", timeZone: tz });
/** 03/12/26 14:30 (ano com 2 dígitos, escrito por extenso nas opções). */
export const fmtDataHoraAno2 = (x: Instante, tz?: string) =>
  dt(x).toLocaleString("pt-BR", { day: "2-digit", month: "2-digit", year: "2-digit", hour: "2-digit", minute: "2-digit", timeZone: tz });
/** Estilo curto do navegador (dateStyle e timeStyle «short»). */
export const fmtDataHoraCurta = (x: Instante, tz?: string) => dt(x).toLocaleString("pt-BR", { dateStyle: "short", timeStyle: "short", timeZone: tz });
/** 14:30 */
export const fmtHora = (x: Instante, tz?: string) => dt(x).toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit", timeZone: tz });
/** 03/12 */
export const fmtDiaMes = (x: Instante, tz?: string) => dt(x).toLocaleDateString("pt-BR", { day: "2-digit", month: "2-digit", timeZone: tz });
/** «quinta-feira, 03/12» (longo) ou «qui., 03/12» (curto): dia da semana com dia e mês. */
export const fmtDiaSemanaMes = (x: Instante, largura: "long" | "short", tz?: string) =>
  dt(x).toLocaleDateString("pt-BR", { weekday: largura, day: "2-digit", month: "2-digit", timeZone: tz });
/** «quinta-feira» */
export const fmtDiaSemana = (x: Instante, tz?: string) => dt(x).toLocaleDateString("pt-BR", { weekday: "long", timeZone: tz });
/** «dezembro de 2026» */
export const fmtMesAno = (x: Instante, tz?: string) => dt(x).toLocaleDateString("pt-BR", { month: "long", year: "numeric", timeZone: tz });
/** Nomes dos meses (janeiro = 0), idênticos ao `Intl` pt-BR; uma lista só para todas as telas (DUP-26). */
export const NOMES_MES = ["janeiro", "fevereiro", "março", "abril", "maio", "junho", "julho", "agosto", "setembro", "outubro", "novembro", "dezembro"];
/** Abreviados em minúsculas (jan, fev…), as três primeiras letras de `NOMES_MES`. */
export const NOMES_MES_CURTO = ["jan", "fev", "mar", "abr", "mai", "jun", "jul", "ago", "set", "out", "nov", "dez"];
/** Primeira letra maiúscula: `NOMES_MES.map(capitalizar)` dá «Janeiro»; `NOMES_MES_CURTO.map(capitalizar)`, «Jan». */
export const capitalizar = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
/** Nome do mês pelo número (0 = janeiro): «janeiro». Independe do fuso. */
export const nomeDoMes = (mes0: number) => NOMES_MES[mes0];
/** «março de 2026» pelo ano e pelo mês (0 = janeiro), sem passar por `Date` nem fuso (DUP-119). Com instante, use fmtMesAno. */
export const mesAno = (ano: number, mes0: number) => `${NOMES_MES[mes0]} de ${ano}`;
/**
 * Nomes dos dias da semana na ordem do `getDay` (0 = domingo), uma lista só para todas as telas (DUP-119).
 * Sem «-feira»: «segunda», como o texto corrido usa; com «-feira», `comFeira`; com maiúscula, `capitalizar`.
 */
export const NOMES_DIA_SEMANA = ["domingo", "segunda", "terça", "quarta", "quinta", "sexta", "sábado"];
/** Abreviados em minúsculas (dom, seg… sáb), as três primeiras letras de `NOMES_DIA_SEMANA`. */
export const NOMES_DIA_SEMANA_CURTO = NOMES_DIA_SEMANA.map((n) => n.slice(0, 3));
/** «segunda» → «segunda-feira» (e «Segunda» → «Segunda-feira»); sábado e domingo ficam como estão. */
export const comFeira = (nome: string) => (/^(?:s[áa]bado|domingo)$/i.test(nome) ? nome : `${nome}-feira`);
/** Índices do `getDay` na ordem que começa na segunda (ISO 8601: segunda = 1 … domingo = 7, aqui na posição 6). */
export const ORDEM_ISO = [1, 2, 3, 4, 5, 6, 0];

/** Dia «AAAA-MM-DD» do instante no fuso `tz` (padrão: Brasília; `null` = fuso do navegador); sem instante, hoje. */
export const diaISO = (x: Instante = new Date(), tz: string | null = FUSO_BRASILIA) => dt(x).toLocaleDateString("sv-SE", { timeZone: tz ?? undefined });
/** «AAAA-MM-DD» do `Date` pelos campos locais (fuso do navegador); nunca `toISOString`, que é UTC e vira o dia depois das 21h em Brasília. */
export const dataLocal = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
/** Soma `dias` e `meses` a um dia «AAAA-MM-DD» no calendário local (o mês estoura para o seguinte, como no `Date`). */
export const somaDias = (iso: string, dias: number, meses = 0) => {
  const [a, m, d] = iso.split("-").map(Number);
  return dataLocal(new Date(a, m - 1 + meses, d + dias));
};
/** Soma `n` meses a um dia «AAAA-MM-DD» mantendo o dia, ou o último do mês de destino (31/01 + 1 = 28/02). */
export const somaMesesISO = (iso: string, n: number) => {
  const [a, m, d] = iso.split("-").map(Number);
  const ultimo = new Date(a, m - 1 + n + 1, 0).getDate();
  return dataLocal(new Date(a, m - 1 + n, Math.min(d, ultimo)));
};
/** Mês «AAAA-MM» `n` meses antes de `ym` (padrão 1; negativo avança). */
export const mesAnterior = (ym: string, n = 1) => {
  const [a, m] = ym.split("-").map(Number);
  return dataLocal(new Date(a, m - 1 - n, 1)).slice(0, 7);
};
/** Os `n` meses «AAAA-MM» até `ate` (padrão: o atual no fuso do navegador), do mais novo ao mais antigo. */
export const listaMeses = (n: number, ate: string = dataLocal(new Date()).slice(0, 7)) => Array.from({ length: n }, (_, i) => mesAnterior(ate, i));
/**
 * «03/12/2026» a partir da data pura «AAAA-MM-DD» (DUP-69); a hora, se vier («AAAA-MM-DDT…»), é ignorada. Mês «AAAA-MM» vira
 * «12/2026». Nunca passa por `Date`: o texto é só reordenado, sem o desvio de fuso. Vazio (ou nulo) devolve `vazio`.
 */
export const fmtDiaISO = (iso?: string | null, vazio = "") => (iso ? iso.slice(0, 10).split("-").reverse().join("/") : vazio);
/**
 * «14/12» a partir de AAAA-MM-DD (a hora, se vier, é ignorada); vazio vira «sem data». Só para a data completa: o mês
 * «AAAA-MM» daria «12/20» (os 5 primeiros caracteres de «12/2026»); para mês use fmtDiaISO, que dá «12/2026».
 */
export const dataCurta = (dia: string) => (dia ? fmtDiaISO(dia).slice(0, 5) : "sem data");
/** Hoje «AAAA-MM-DD» no fuso `tz` (padrão: Brasília; `null` = fuso do navegador). */
export const hojeISO = (tz: string | null = FUSO_BRASILIA) => diaISO(new Date(), tz);
/**
 * Os atalhos de período das telas (DUP-228). Funções puras: o relógio entra por `hoje` («AAAA-MM-DD»; padrão: hoje em
 * Brasília), para o teste fixar a data. Cada tela escolhe o seu jeito de contar (semana, inclusivo) e mantém o intervalo
 * que já tinha; unificar é decisão do Rafael (PENDENCIAS.md).
 */
/** Primeiro e último dia do mês de `hoje` deslocado `deslocar` meses (−1 = mês passado, 1 = próximo). */
export const intervaloDoMes = (deslocar = 0, hoje: string = hojeISO()) => {
  const [a, m] = hoje.split("-").map(Number);
  return { de: dataLocal(new Date(a, m - 1 + deslocar, 1)), ate: dataLocal(new Date(a, m + deslocar, 0)) };
};
/** Período de uma lista: intervalo «AAAA-MM-DD» e o rótulo do botão («Dezembro de 2026», «Hoje»…). Vazio em `de`/`ate` = todo o período. */
export type Periodo = { de: string; ate: string; rotulo: string };
/** O mês do `Date` (campos locais, sem passar pelo fuso) como período. Para «este mês» use `periodoDoMes()`, que parte do dia de Brasília. */
export function mesDe(d: Date): Periodo {
  const ini = new Date(d.getFullYear(), d.getMonth(), 1);
  return { ...intervaloDoMes(0, dataLocal(d)), rotulo: capitalizar(fmtMesAno(ini)) };
}
/** Período do mês de `hoje` (padrão: Brasília) deslocado `deslocar` meses: −1 mês passado, 0 este mês, 1 próximo. É o período inicial das listas (ROB-152). */
export function periodoDoMes(deslocar = 0, hoje: string = hojeISO()): Periodo {
  const [a, m] = hoje.split("-").map(Number);
  return mesDe(new Date(a, m - 1 + deslocar, 1));
}
/** Semana que contém `hoje`, de 7 dias: `inicio` 1 começa na segunda (ISO, Relatórios), 0 no domingo (Estoque). */
export const intervaloDaSemana = (inicio: 0 | 1, hoje: string = hojeISO()) => {
  const [a, m, d] = hoje.split("-").map(Number);
  const de = somaDias(hoje, -((new Date(a, m - 1, d).getDay() - inicio + 7) % 7));
  return { de, ate: somaDias(de, 6) };
};
/**
 * Últimos `n` dias até `hoje`. `inclusivo` (padrão): hoje conta, então 7 dias = hoje − 6 (Painel). Sem ele, começa `n`
 * dias antes de hoje, ou seja, tem n + 1 dias na tela (Estoque, «Últimos 30 dias»).
 */
export const ultimosDias = (n: number, hoje: string = hojeISO(), inclusivo = true) => ({ de: somaDias(hoje, -(inclusivo ? n - 1 : n)), ate: hoje });
/** Intervalo «Últimos 30 dias» em Brasília: de = 30 dias antes de `agora`, ate = hoje (ambos AAAA-MM-DD). */
export const ultimos30Dias = (agora: Instante = new Date()) => ultimosDias(30, diaISO(agora), false);
/** Mês «AAAA-MM» de hoje (ou do instante) em Brasília. */
export const mesISO = (x: Instante = new Date(), tz: string | null = FUSO_BRASILIA) => diaISO(x, tz).slice(0, 7);

/** "2026-11-08T14:30:00Z" → valor de <input type="datetime-local"> no fuso `tz` (padrão: Brasília); sem valor, agora. */
export function paraInputDataHora(iso?: string | null, tz: string = FUSO_BRASILIA) {
  const d = iso ? new Date(iso) : new Date();
  const p = new Intl.DateTimeFormat("sv-SE", { timeZone: tz, year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" }).format(d);
  return p.replace(" ", "T");
}

/** Milissegundos que o relógio de `tz` está à frente do UTC no instante `ms` (Brasília hoje: −3 h). */
function deslocamento(ms: number, tz: string) {
  const p = new Intl.DateTimeFormat("en-US", { timeZone: tz, hourCycle: "h23", year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", second: "2-digit" }).formatToParts(ms);
  const n = (t: Intl.DateTimeFormatPartTypes) => Number(p.find((x) => x.type === t)!.value);
  return Date.UTC(n("year"), n("month") - 1, n("day"), n("hour"), n("minute"), n("second")) - Math.floor(ms / 1000) * 1000;
}

/**
 * Inverso de `paraInputDataHora`: valor de <input type="datetime-local"> («2026-11-08T14:30») no fuso `tz` → ISO em UTC.
 * Valor vazio ou inválido lança `RangeError`: confira o campo antes de chamar (o input devolve "" para hora pela metade).
 * Hora que não existe (início do horário de verão) volta uma hora; na sobreposição, fica a do horário de verão.
 */
export function deInputDataHora(valor: string, tz: string = FUSO_BRASILIA) {
  const [dia, hora = "00:00"] = valor.split("T");
  const [a, m, d] = dia.split("-").map(Number);
  const [h, min, s = 0] = hora.split(":").map(Number);
  const parede = Date.UTC(a, m - 1, d, h, min, s);
  // Duas passadas: o deslocamento muda na virada do horário de verão (o da primeira pode ser o do outro lado).
  const ms = parede - deslocamento(parede, tz);
  return new Date(parede - deslocamento(ms, tz)).toISOString();
}

/** Minutos desde a meia-noite do instante, no fuso `tz` (padrão: Brasília). */
export function minutosDoDia(x: Instante, tz: string = FUSO_BRASILIA): number {
  const p = new Intl.DateTimeFormat("en-GB", { timeZone: tz, hour: "2-digit", minute: "2-digit", hourCycle: "h23" }).formatToParts(dt(x));
  return Number(p.find((y) => y.type === "hour")!.value) * 60 + Number(p.find((y) => y.type === "minute")!.value);
}

/** «Agora» em Brasília como Date cujos campos locais (getDate, getHours…) mostram a hora de Brasília. */
export const agoraBrasilia = () => new Date(new Date().toLocaleString("en-US", { timeZone: FUSO_BRASILIA }));

const meiaNoite = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
/** Dias de calendário (fuso do navegador) de `x` até `agora`: 0 = hoje, 1 = ontem, negativo = no futuro. */
export const diasCorridos = (x: Instante, agora: Instante = new Date()) => Math.round((meiaNoite(dt(agora)) - meiaNoite(dt(x))) / 86_400_000);

export type OpcoesHaTempo = {
  /** Texto quando não há data (padrão: vazio). */
  vazio?: string;
  /**
   * O que vem depois das horas:
   * - "dias" (padrão): passadas 24 h, «há 2 dias»;
   * - "data": passadas 24 h, a data e hora «03/12/2026 14:30»;
   * - "ontem": as horas valem só no mesmo dia do calendário; depois, «ontem 17:05» e «16/11 10:40».
   */
  depoisDe?: "dias" | "data" | "ontem";
  /** Minutos e horas: "perto" (padrão, `Math.round`) ou "baixo" (`Math.floor`: 59 s ainda é «agora»). */
  arredonda?: "perto" | "baixo";
  /** Instante de referência (padrão: agora). */
  agora?: Date;
};

/** Tempo desde `iso` (DUP-69): «agora», «há 5 min», «há 2 h» e, depois, o que `depoisDe` pedir. Futuro conta como «agora». */
export function haTempo(iso?: string | null, { vazio = "", depoisDe = "dias", arredonda = "perto", agora = new Date() }: OpcoesHaTempo = {}): string {
  if (!iso) return vazio;
  const d = new Date(iso);
  const r = arredonda === "baixo" ? Math.floor : Math.round;
  const min = r((agora.getTime() - d.getTime()) / 60_000);
  if (min < 1) return "agora";
  if (min < 60) return `há ${min} min`;
  if (depoisDe === "ontem") {
    const dias = diasCorridos(d, agora);
    if (dias === 0) return `há ${r(min / 60)} h`;
    if (dias === 1) return `ontem ${fmtHora(d)}`;
    return `${fmtDiaMes(d)} ${fmtHora(d)}`;
  }
  if (min < 1440) return `há ${r(min / 60)} h`;
  return depoisDe === "data" ? fmtDataHora(d) : `há ${contagem(r(min / 1440), "dia", "dias")}`;
}

/** «há 5 min»; sem data, «nunca» (canais e webhooks, DUP-168). */
export const haTempoNunca = (iso?: string | null) => haTempo(iso, { vazio: "nunca" });
/** Título de um grupo por dia («AAAA-MM-DD», no fuso do navegador): «Hoje», «Ontem» ou a data. */
export function rotuloDia(chave: string) {
  const hoje = hojeISO(null);
  if (chave === hoje) return "Hoje";
  if (chave === somaDias(hoje, -1)) return "Ontem";
  return fmtDiaISO(chave);
}
