/** Marca (`marcada = true`) ou desmarca `id` numa lista de ids marcados: a conta que as listas repetiam em cada `onChange` do menu «Colunas». */
export function alternarNaLista<T extends string>(lista: T[], id: T, marcada: boolean): T[] {
  return marcada ? [...lista, id] : lista.filter((x) => x !== id);
}
