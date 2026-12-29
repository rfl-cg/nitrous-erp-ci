// Ler número digitado no formato brasileiro (DUP-51, ROB-16, ROB-18). Só funções puras, sem dependências:
// o ERP (apps/web) e o console do dono (apps/console) usam a mesma conta, cada um no seu bundle.

/** "1.234,5" ou "1234.5" → 1234.5 (NaN se vazio). */
export function parseNum(s: string | number | undefined | null): number {
  if (s === null || s === undefined) return NaN;
  if (typeof s === "number") return s;
  let t = s.trim().replace(/^R\$\s*/, "");
  if (!t) return NaN;
  if (t.includes(",")) t = t.replace(/\./g, "").replace(",", ".");
  return Number(t);
}

/** Normaliza a entrada sem passar por Number, que pode perder dígitos significativos. */
export function decimalApi(s: string) {
  const texto = s.trim().replace(/^R\$\s*/, "");
  return texto.includes(",") ? texto.replace(/\./g, "").replace(",", ".") : texto;
}

/** Como `parseNum`, mas vazio ou inválido vira 0 (campos opcionais de valor). */
export function parseNumOuZero(s: string | number | undefined | null): number {
  const n = parseNum(s);
  return Number.isFinite(n) ? n : 0;
}

// ---------- arredondar (DUP-87) ----------
// A conta é a de sempre nas telas: `Math.round(n * 10^casas) / 10^casas` (meio para cima no binário, sem `Number.EPSILON`).
// Por isso 1.005 vira 1 e 2.675 vira 2.67, como antes; o servidor arredonda em decimal e só ele vale para o total gravado.

/** Arredonda para `casas` decimais (padrão 2, reais): 1.234 → 1.23; 3 casas para quantidade, 4 para preço unitário. */
export function arred(n: number, casas = 2): number {
  const f = 10 ** casas;
  return Math.round(n * f) / f;
}

/** Reais → centavos inteiros: 12.5 → 1250. */
export function paraCentavos(n: number): number {
  return Math.round(n * 100);
}
