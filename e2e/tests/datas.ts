// Datas relativas para os testes E2E. As telas de lista abrem no mês corrente e
// o relógio da empresa é o de America/Bahia (UTC-3): a massa que só precisa cair
// na lista do mês usa estes auxiliares e vale em qualquer dia. Regra com corte no
// calendário (fiscal, reforma tributária, vencimento) usa data fixa ou page.clock
// (QUAL-58: docs/ARQUITETURA.md, «E2E: specs que não dependem do dia de hoje»).

const DIA_MS = 86_400_000;

/**
 * Dia fixo dos specs fiscais (TEST-129): no passado, antes dos cortes de 14/12/2026 (NT 2026.005) e de 01/01/2027 (IBS/CBS) e já na
 * tabela de IBS/CBS por NBS que vale desde 01/12/2026 (a mesma do «hoje» do servidor). Serve para XML importado, rascunho, venda e
 * compra; a nota emitida de verdade leva a hora do envio.
 */
export const DIA_FISCAL = "2026-12-10";
/** Meio-dia de Brasília do `DIA_FISCAL`, para `page.clock.setFixedTime` antes do `goto`: as listas abrem no mês do navegador. */
export const MEIO_DIA_FISCAL = `${DIA_FISCAL}T12:00:00-03:00`;

/**
 * Dia (YYYY-MM-DD) de um instante no calendário de America/Bahia, UTC-3 o ano todo. É o mesmo dia de
 * America/Sao_Paulo desde o fim do horário de verão (2019), o fuso do servidor e do navegador do E2E
 * (scripts/datas-e2e.test.mjs prova, instante a instante). Use no lugar de `toLocaleDateString("sv-SE", …)`.
 */
export function diaDe(d: Date): string {
  return new Date(d.getTime() - 3 * 3_600_000).toISOString().slice(0, 10);
}

/** Hoje (YYYY-MM-DD) no calendário de America/Bahia. */
export function hoje(): string {
  return diaDe(new Date(Date.now()));
}

function ultimoDiaDo(ano: number, mes: number): number {
  return new Date(Date.UTC(ano, mes, 0)).getUTCDate();
}

const doisDigitos = (n: number) => String(n).padStart(2, "0");

/** Dia `n` do mês corrente, limitado ao último dia (dia 31 em mês curto vira o último). */
export function diaDoMes(n: number): string {
  const [a, m] = hoje().split("-").map(Number);
  return `${a}-${doisDigitos(m)}-${doisDigitos(Math.min(Math.max(n, 1), ultimoDiaDo(a, m)))}`;
}

/** Primeiro dia do mês corrente (YYYY-MM-01), usado como competência. */
export function competenciaAtual(): string {
  return diaDoMes(1);
}

export function somarDias(iso: string, n: number): string {
  return new Date(Date.parse(`${iso.slice(0, 10)}T12:00:00Z`) + n * DIA_MS).toISOString().slice(0, 10);
}

/** Soma meses mantendo o dia (limitado ao último dia do mês de destino). */
export function somarMeses(iso: string, n: number): string {
  const [a, m, d] = iso.slice(0, 10).split("-").map(Number);
  const total = a * 12 + (m - 1) + n;
  const ano = Math.floor(total / 12);
  const mes = (total % 12) + 1;
  return `${ano}-${doisDigitos(mes)}-${doisDigitos(Math.min(d, ultimoDiaDo(ano, mes)))}`;
}

/** YYYY-MM-DD -> DD/MM/YYYY. */
export function formatarBR(iso: string): string {
  const [a, m, d] = iso.slice(0, 10).split("-");
  return `${d}/${m}/${a}`;
}

/** YYYY-MM-DD -> YYYYMMDD (OFX). */
export function compacta(iso: string): string {
  return iso.slice(0, 10).replaceAll("-", "");
}

const MESES_ABREV = ["jan", "fev", "mar", "abr", "mai", "jun", "jul", "ago", "set", "out", "nov", "dez"];
/** YYYY-MM-DD -> "nov/2026". */
export function mesAbrev(iso: string): string {
  const [a, m] = iso.split("-");
  return `${MESES_ABREV[Number(m) - 1]}/${a}`;
}

/** Último dia do mês corrente. */
export function fimDoMes(): string {
  return diaDoMes(31);
}
