// O limite das ações em lote de cadastros (o mesmo `maxItems` da API), puro e testado em node.
export const LIMITE_DO_LOTE = 1000;

/** O que impede a ação em lote com `marcados` cadastros; `null`: pode seguir. */
export function impedimentoDoLote(marcados: number, um: string, varios: string): string | null {
  if (!marcados) return `Selecione ${um}`;
  return marcados > LIMITE_DO_LOTE ? `Selecione no máximo 1.000 ${varios}` : null;
}
