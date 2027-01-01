import type { Schemas } from "@nitrous/api-client";
import { ArrowsCounterClockwise, Bell, Cake, CalendarBlank, CheckSquare, Checks, CreditCard, FileText, MapPin, Megaphone, Package, GoogleLogo, MicrosoftOutlookLogo, PhoneCall, Receipt, Repeat, Scales, ShoppingCart, Truck, type Icon } from "@phosphor-icons/react";
import { NOMES_DIA_SEMANA, NOMES_DIA_SEMANA_CURTO, NOMES_MES, capitalizar, comFeira, dataCurta, deInputDataHora, FUSO_BRASILIA, fmtDiaISO, hojeISO, mesAno, somaDias, somaMesesISO, minutosDoDia as minutosDoDiaTz } from "../../lib/datas.ts";
import { plural } from "../../lib/plural.ts";

export type Item = Schemas["AgendaItem"];
export type Camada = Schemas["AgendaCamada"];
export type Prefs = Schemas["AgendaPreferencias"];
export type VisaoTipo = "dia" | "semana" | "mes" | "lista";

export const TZ = FUSO_BRASILIA;

export const CAMADAS: { chave: string; nome: string; icone: Icon; cor: string; dica?: string }[] = [
  { chave: "meus", nome: "Meus itens", icone: CalendarBlank, cor: "var(--accent)" },
  { chave: "vendas", nome: "Vendas", icone: Receipt, cor: "var(--c1)" },
  { chave: "financeiro", nome: "Financeiro", icone: CreditCard, cor: "var(--c3)" },
  { chave: "aniversarios", nome: "Aniversários", icone: Cake, cor: "var(--ag-niver)" },
  { chave: "entregas", nome: "Entregas", icone: Truck, cor: "var(--c4)" },
  { chave: "visitas", nome: "Visitas", icone: MapPin, cor: "var(--success)" },
  { chave: "estoque", nome: "Estoque", icone: Package, cor: "var(--text-2)" },
  { chave: "retomadas", nome: "Retomar orçamentos", icone: ArrowsCounterClockwise, cor: "var(--c2)" },
  { chave: "compras", nome: "Entregas de compra", icone: ShoppingCart, cor: "var(--ag-compras)" },
  { chave: "cheques", nome: "Cheques a depositar", icone: Checks, cor: "var(--c3)" },
  { chave: "fiscal", nome: "Fiscal", icone: FileText, cor: "var(--c1)" },
  { chave: "marketing", nome: "Marketing", icone: Megaphone, cor: "var(--c4)", dica: "Campanhas agendadas e passos da régua de cobrança. Os passos da régua aparecem apenas para quem também pode consultar contas a receber." },
  { chave: "obrigacoes", nome: "Obrigações", icone: Scales, cor: "var(--c3)", dica: "Vencimentos fiscais por regime da loja (DAS, PIS e Cofins, IRPJ, CSLL), apenas para consulta. Confirme com a sua contabilidade." },
  { chave: "cadencias", nome: "Cadências", icone: Repeat, cor: "var(--c2)", dica: "Passos das cadências de contato (ligar, WhatsApp, visita, pós-venda) dos clientes, prospecções e oportunidades que você acompanha. O envio de mensagem sempre depende da sua confirmação." },
  { chave: "google", nome: "Google Agenda", icone: GoogleLogo, cor: "var(--text-2)", dica: "Horários que você marcou como ocupado no Google. Apenas o horário é importado: nenhum título ou detalhe." },
  { chave: "outlook", nome: "Outlook", icone: MicrosoftOutlookLogo, cor: "var(--text-2)", dica: "Horários que você marcou como ocupado no Outlook. Apenas o horário é importado: nenhum título ou detalhe." },
];
export const camadaDe = (chave: string) => CAMADAS.find((c) => c.chave === chave) ?? CAMADAS[0]!;

export const TIPOS: { valor: Item["tipo"]; nome: string; icone: Icon }[] = [
  { valor: "compromisso", nome: "Compromisso", icone: CalendarBlank },
  { valor: "tarefa", nome: "Tarefa", icone: CheckSquare },
  { valor: "lembrete", nome: "Lembrete", icone: Bell },
  { valor: "retorno", nome: "Retorno", icone: PhoneCall },
];
export const tipoDe = (tipo: string) => TIPOS.find((t) => t.valor === tipo) ?? TIPOS[0]!;
export const iconeDoItem = (it: Item): Icon => (it.camada === "meus" ? tipoDe(it.tipo).icone : camadaDe(it.camada).icone);
export const nomeDoTipo = (it: Item) => (it.camada === "meus" ? tipoDe(it.tipo).nome : camadaDe(it.camada).nome);

// ---------- Datas (dia = AAAA-MM-DD de Brasília) ----------
export { hojeISO };
const utc = (iso: string) => new Date(iso + "T12:00:00Z");
export const addDias = (iso: string, n: number) => somaDias(iso, n);
export const diaSemana = (iso: string) => utc(iso).getUTCDay(); // 0 = domingo
export const inicioSemana = (iso: string) => addDias(iso, -diaSemana(iso));
export const inicioMes = (iso: string) => iso.slice(0, 8) + "01";
export const addMeses = (iso: string, n: number) => somaDias(inicioMes(iso), 0, n);
export const diasDe = (de: string, n: number) => Array.from({ length: n }, (_, i) => addDias(de, i));

export const DOW = NOMES_DIA_SEMANA_CURTO;
export const DOW_LONGO = NOMES_DIA_SEMANA.map(comFeira);
export const nomeMes = (iso: string) => mesAno(Number(iso.slice(0, 4)), Number(iso.slice(5, 7)) - 1);
export const diaLongo = (iso: string) => `${DOW_LONGO[diaSemana(iso)]}, ${Number(iso.slice(8, 10))} de ${NOMES_MES[Number(iso.slice(5, 7)) - 1]}`;

/** Hora e minuto de um instante, em Brasília. */
export const minutosDoDia = (iso: string): number => minutosDoDiaTz(iso, TZ);
export const hhmm = (min: number) => `${String(Math.floor(min / 60) % 24).padStart(2, "0")}:${String(min % 60).padStart(2, "0")}`;
export const horaDe = (iso: string) => hhmm(minutosDoDia(iso));

/** Instante (ISO em UTC, com Z) de um dia e de uma hora «HH:MM» de Brasília; o deslocamento vem do `Intl` (horário de verão de 2018 incluso). */
export const instante = (dia: string, hora = "00:00") => deInputDataHora(`${dia}T${hora}`);
export const instanteMin = (dia: string, min: number) => {
  const d = Math.floor(min / 1440);
  return instante(d ? addDias(dia, d) : dia, hhmm(min % 1440));
};

/** Dias do intervalo que o item ocupa (o fim de madrugada de um item que cruza a meia-noite vale para o dia seguinte). */
export const quandoTexto = (it: Item) => (it.dia_todo || it.camada !== "meus" ? "o dia todo" : it.fim ? `${horaDe(it.inicio)} – ${horaDe(it.fim)}` : horaDe(it.inicio));

// ---------- Visão ----------
/** Dias que a lista mostra: 31, mais 30 a cada «Ver mais». As setas andam o mesmo tanto, sem repetir o último dia. */
export const diasDaLista = (verMais = 0) => 31 + 30 * verMais;

export function intervaloDaVisao(v: VisaoTipo, ref: string, verMais = 0): { de: string; ate: string } {
  switch (v) {
    case "dia":
      return { de: ref, ate: ref };
    case "semana": {
      const i = inicioSemana(ref);
      return { de: i, ate: addDias(i, 6) };
    }
    case "mes": {
      const i = inicioSemana(inicioMes(ref));
      return { de: i, ate: addDias(i, 41) };
    }
    default:
      return { de: ref, ate: addDias(ref, diasDaLista(verMais) - 1) };
  }
}

export function tituloDaVisao(v: VisaoTipo, ref: string, verMais = 0): string {
  if (v === "dia") return diaLongo(ref);
  if (v === "mes") return capitalizar(nomeMes(ref));
  const { de, ate } = intervaloDaVisao(v, ref, verMais);
  if (v === "lista") return `${dataCurta(de)} a ${dataCurta(ate)}`;
  return de.slice(5, 7) === ate.slice(5, 7) ? `${Number(de.slice(8))} a ${Number(ate.slice(8))} de ${NOMES_MES[Number(de.slice(5, 7)) - 1]}` : `${Number(de.slice(8))} de ${NOMES_MES[Number(de.slice(5, 7)) - 1]?.slice(0, 3)} a ${Number(ate.slice(8))} de ${NOMES_MES[Number(ate.slice(5, 7)) - 1]?.slice(0, 3)}`;
}

export const passo = (v: VisaoTipo, ref: string, n: number, verMais = 0) => (v === "dia" ? addDias(ref, n) : v === "semana" ? addDias(ref, 7 * n) : v === "mes" ? addMeses(ref, n) : addDias(ref, diasDaLista(verMais) * n));

export const HORA_PX = 52;
export const ALTURA_DIA = HORA_PX * 24;

// ---------- Repetição (AG-07) ----------
/** Chave de lista: a série repetida aparece uma vez por ocorrência com o mesmo id. */
export const chaveItem = (it: Item) => (it.ocorrencia ? `${it.id}@${it.ocorrencia}` : it.id);

export type Escopo = "so_esta" | "esta_e_proximas" | "todas";
export const ESCOPOS: { v: Escopo; r: string; d: string }[] = [
  { v: "so_esta", r: "Somente este", d: "Somente esta data" },
  { v: "esta_e_proximas", r: "Este e os próximos", d: "Divide a repetição a partir desta data" },
  { v: "todas", r: "Todos", d: "A repetição inteira" },
];

export type Repeticao = {
  freq: "" | "DAILY" | "WEEKLY" | "MONTHLY" | "YEARLY";
  intervalo: number;
  dias: string[]; // códigos RRULE: SU, MO…
  mensal: "dia" | "ultimo" | "util";
  fim: "nunca" | "ate" | "vezes";
  ate: string; // AAAA-MM-DD
  vezes: number;
  /** BYMONTHDAY e BYMONTH gravados que a tela não edita, para remontar sem perdê-los (mensal: só 29 a 31, que mês curto encurta) */
  diaMes?: number;
  mes?: number;
};
export const SEM_REPETICAO: Repeticao = { freq: "", intervalo: 1, dias: [], mensal: "dia", fim: "nunca", ate: "", vezes: 10 };
export const COD_DIA = ["SU", "MO", "TU", "WE", "TH", "FR", "SA"]; // mesma ordem de DOW (0 = domingo)
export const UNIDADE: Record<string, string> = { DAILY: "dias", WEEKLY: "semanas", MONTHLY: "meses", YEARLY: "anos" };

/** Lê o texto da regra que a API devolve (subconjunto de RRULE). */
export function lerRegra(s: string): Repeticao {
  const r: Repeticao = { ...SEM_REPETICAO, dias: [] };
  if (!s) return r;
  const m = new Map(s.split(";").map((p) => p.split("=") as [string, string]));
  r.freq = (m.get("FREQ") ?? "") as Repeticao["freq"];
  r.intervalo = Number(m.get("INTERVAL") ?? 1) || 1;
  if (m.get("BYSETPOS") === "-1") r.mensal = "util";
  else {
    r.dias = (m.get("BYDAY") ?? "").split(",").filter(Boolean);
    if (m.get("BYMONTHDAY") === "-1") r.mensal = "ultimo";
  }
  const diaMes = Number(m.get("BYMONTHDAY") ?? 0);
  if (diaMes > (r.freq === "YEARLY" ? 0 : 28)) r.diaMes = diaMes;
  if (m.has("BYMONTH")) r.mes = Number(m.get("BYMONTH"));
  if (m.has("COUNT")) {
    r.fim = "vezes";
    r.vezes = Number(m.get("COUNT"));
  } else if (m.has("UNTIL")) {
    const u = m.get("UNTIL")!;
    r.fim = "ate";
    r.ate = `${u.slice(0, 4)}-${u.slice(4, 6)}-${u.slice(6, 8)}`;
  }
  return r;
}

/** O «dia» é a ocorrência do dia `diaMes` no mês (o do próprio dia, se não vier outro): mês curto cai no último dia, como no servidor. */
const caiEm = (dia: string, diaMes: number, mes = Number(dia.slice(5, 7))) => somaMesesISO(`${dia.slice(0, 4)}-01-${String(diaMes).padStart(2, "0")}`, mes - 1) === dia;

/** O dia do mês de «Todo mês, no dia N»: o gravado (29 a 31) enquanto «dia» for a ocorrência dele, senão o do próprio dia. */
export const diaDaMensal = (r: Repeticao, dia: string) => (r.diaMes && caiEm(dia, r.diaMes) ? r.diaMes : Number(dia.slice(8, 10)));

/**
 * Monta o texto da regra. «dia» é o dia da primeira ocorrência (o dia do mês de «Todo mês»). O dia e o mês gravados continuam
 * enquanto «dia» for uma ocorrência deles; mudada a data, vale a nova.
 */
export function montaRegra(r: Repeticao, dia: string): string {
  if (!r.freq) return "";
  const p = [`FREQ=${r.freq}`];
  if (r.intervalo > 1) p.push(`INTERVAL=${r.intervalo}`);
  if (r.freq === "WEEKLY" && r.dias.length) p.push(`BYDAY=${COD_DIA.filter((c) => r.dias.includes(c)).join(",")}`);
  if (r.freq === "MONTHLY") {
    if (r.mensal === "util") p.push("BYDAY=MO,TU,WE,TH,FR", "BYSETPOS=-1");
    else p.push(`BYMONTHDAY=${r.mensal === "ultimo" ? -1 : diaDaMensal(r, dia)}`);
  }
  if (r.freq === "YEARLY" && caiEm(dia, r.diaMes ?? Number(dia.slice(8, 10)), r.mes)) {
    if (r.mes) p.push(`BYMONTH=${r.mes}`);
    if (r.diaMes) p.push(`BYMONTHDAY=${r.diaMes}`);
  }
  if (r.fim === "vezes") p.push(`COUNT=${Math.max(1, Math.min(999, r.vezes || 1))}`);
  if (r.fim === "ate" && r.ate) p.push(`UNTIL=${r.ate.replaceAll("-", "")}`);
  return p.join(";");
}

/** Texto curto da regra para o detalhe («Toda semana: seg, qua»). */
export function descreveRegra(s: string): string {
  const r = lerRegra(s);
  if (!r.freq) return "";
  let t = r.intervalo > 1 ? `A cada ${r.intervalo} ${UNIDADE[r.freq]}` : { DAILY: "Todo dia", WEEKLY: "Toda semana", MONTHLY: "Todo mês", YEARLY: "Todo ano" }[r.freq];
  if (r.freq === "WEEKLY" && r.dias.length) t += `: ${COD_DIA.map((c, i) => (r.dias.includes(c) ? DOW[i] : "")).filter(Boolean).join(", ")}`;
  if (r.freq === "MONTHLY") t += r.mensal === "util" ? ", no último dia útil" : r.mensal === "ultimo" ? ", no último dia" : "";
  if (r.fim === "vezes") t += `, ${r.vezes} ${plural(r.vezes, "vez", "vezes")}`;
  if (r.fim === "ate") t += `, até ${fmtDiaISO(r.ate)}`;
  return t;
}

/** As visões da Agenda, iguais no computador e no celular. */
export const VISOES: { v: VisaoTipo; r: string }[] = [
  { v: "dia", r: "Dia" },
  { v: "semana", r: "Semana" },
  { v: "mes", r: "Mês" },
  { v: "lista", r: "Lista" },
];
