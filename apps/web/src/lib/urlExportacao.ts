// DUP-240: a URL de exportação de uma lista (`/<rota>/exportar?…`), a mesma nas listas de pessoas e de itens.
// Parte pura (testada em node): `formato` sempre entra, `sort` e `order` quando a lista tem ordenação; os filtros só quando preenchidos, e `ignorar` tira os que
// só existem na tela (ex.: o nome do fornecedor, que a API não conhece).
export type FormatoExportacao = "xlsx" | "csv";

export function urlExportacao(rota: string, formato: FormatoExportacao, sort: { campo: string; ordem: string } | null, filtros: Record<string, string | boolean | undefined>, ignorar: readonly string[] = []): string {
  const params = new URLSearchParams(sort ? { formato, sort: sort.campo, order: sort.ordem } : { formato });
  for (const [k, v] of Object.entries(filtros)) if (v && !ignorar.includes(k)) params.set(k, String(v));
  return `/${rota}/exportar?${params}`;
}
