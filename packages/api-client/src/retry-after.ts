// Lê o cabeçalho `Retry-After` (segundos ou data HTTP). Sem dependências: o teste de unidade e o ApiError carregam sozinhos.
// Só dígitos são segundos; `-` e dígitos (negativo) vale 0. Data só quando o valor tem letra: as três formas de data HTTP da RFC 9110
// trazem o nome do dia ou do mês. O resto («1.5», «+3», «1e3», «2026-12-04») é ilegível e vale `padrao` (o `Date.parse` do V8 aceitaria
// «1.5» como uma data de 2001 e a espera viraria 0).

/** Segundos de espera de um `Retry-After`; ausente ou ilegível vale `padrao` (0), negativo vale 0 e o resultado fica em `max` (sem teto por padrão). */
export function lerRetryAfter(valor: string | null | undefined, { padrao = 0, max = Infinity }: { padrao?: number; max?: number } = {}, agora = Date.now()): number {
  const v = (valor ?? "").trim();
  if (!v) return padrao;
  let s: number;
  if (/^\d+$/.test(v)) s = Number(v);
  else if (/^-\d+$/.test(v)) s = 0;
  else if (/[A-Za-z]/.test(v)) s = (Date.parse(v) - agora) / 1000;
  else return padrao;
  if (!Number.isFinite(s)) return padrao;
  s = Math.ceil(s);
  return Math.min(max, Math.max(0, s));
}
