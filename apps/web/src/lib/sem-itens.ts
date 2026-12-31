/**
 * Lista vazia estável (QUAL-08b): use no lugar de `?? []` quando o resultado entra em `useMemo`/`useEffect`.
 * O `[]` literal cria uma lista nova a cada render e recalcula o gancho à toa enquanto os dados não chegam.
 * Congelada: ninguém pode empurrar item nela e contaminar as outras telas.
 */
export const SEM_ITENS: never[] = Object.freeze([]) as unknown as never[];
