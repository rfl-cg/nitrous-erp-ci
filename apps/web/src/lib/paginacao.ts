// Contas do rodapé de paginação (DUP-234), sem React para o teste de unidade carregar direto.

/** Número inteiro >= 0; `total` desconhecido (undefined, null, NaN, negativo) conta como zero itens. */
function quantos(n: number | null | undefined): number {
  return typeof n === "number" && Number.isFinite(n) && n > 0 ? Math.floor(n) : 0;
}

/** Quantas páginas existem. Sempre >= 1 (lista vazia tem a página 1), para o «1/1» não virar «1/0». */
export function totalPaginas(total: number | null | undefined, tamanho: number): number {
  const t = quantos(total);
  return tamanho > 0 ? Math.max(1, Math.ceil(t / tamanho)) : 1;
}

/** «1–20» da página `pagina` de uma lista de `total` itens; «0» quando não há nenhum. */
export function faixaDaPagina(pagina: number, total: number | null | undefined, tamanho: number): string {
  const t = quantos(total);
  if (t === 0 || tamanho <= 0) return "0";
  const de = (Math.max(1, pagina) - 1) * tamanho + 1;
  return `${de}–${Math.min(Math.max(1, pagina) * tamanho, t)}`;
}
