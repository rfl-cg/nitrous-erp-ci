// DUP-240: a URL de exportação de uma lista (`/<rota>/exportar?…`), a mesma nas listas de pessoas e de itens.
// Parte pura (testada em node): `formato`, `sort` e `order` sempre entram; os filtros só quando preenchidos, e `ignorar` tira os que
// só existem na tela (ex.: o nome do fornecedor, que a API não conhece).
export type FormatoExportacao = "xlsx" | "csv";

export function urlExportacao(rota: string, formato: FormatoExportacao, sort: { campo: string; ordem: string }, filtros: Record<string, string>, ignorar: readonly string[] = []): string {
  const params = new URLSearchParams({ formato, sort: sort.campo, order: sort.ordem });
  for (const [k, v] of Object.entries(filtros)) if (v && !ignorar.includes(k)) params.set(k, v);
  return `/${rota}/exportar?${params}`;
}
