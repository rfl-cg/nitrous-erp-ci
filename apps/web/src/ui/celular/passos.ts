// As regras de avanço dos Passos: uma etapa só avança com o que ela pede preenchido, e voltar é sempre livre.
// Puro, sem React nem DOM (`apps/web/tests/celular-passos.test.mjs`).

/** O que falta para seguir: `texto` vira o rótulo do botão («Selecione o cliente») e `ir` leva ao campo. */
export type Falta = { texto: string; ir: () => void };

/** A primeira exigência não atendida, na ordem em que os campos aparecem. */
export function primeiraFalta<T extends { falta: boolean }>(exigencias: readonly T[]): T | undefined {
  return exigencias.find((e) => e.falta);
}

/**
 * Até onde dá para ir: voltar é livre; adiante, só se nenhuma etapa antes do destino tiver pendência
 * (senão o destino é a primeira etapa pendente).
 */
export function passoAlcancavel(pendentes: readonly boolean[], atual: number, destino: number): number {
  const alvo = Math.max(0, Math.min(destino, pendentes.length - 1));
  if (alvo <= atual) return alvo;
  const primeiro = pendentes.slice(0, alvo).indexOf(true);
  return primeiro < 0 ? alvo : primeiro;
}
