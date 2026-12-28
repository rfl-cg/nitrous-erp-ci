// A lista em ordem de agenda (ListaAZ): o contrato dos dados, a lista local e a conta das posições. Puro, sem React nem
// DOM (`apps/web/tests/celular-az.test.mjs`).
import { semAcento } from "../../lib/texto.ts"; // ".ts" explícito: os testes rodam direto no Node
import { inicial } from "./grupos.ts";

/** Uma letra que tem gente, e quanta. */
export type LetraAZ = { letra: string; total: number };

/**
 * De onde a ListaAZ tira as pessoas. A ordem é a de agenda: letra inicial sem acento nem diferença de maiúscula, «#»
 * (o que não começa por letra) por último e, dentro da letra, o nome. O índice conta pela lista inteira: a posição 0 é a
 * primeira pessoa da primeira letra.
 * - Lista inteira no aparelho: `fonteLocal(itens, nomeDe)`.
 * - Servidor que pagina: `letras` vem de uma consulta só (quantas pessoas há por letra), `item(i)` olha nas páginas já
 *   recebidas e `precisa(de, ate)` pede as que cobrem o trecho. O servidor tem de ordenar pela mesma regra.
 * Como o tamanho de cada letra é conhecido antes dos nomes, saltar para uma letra cai nela mesmo sem as páginas do meio.
 */
export type FonteAZ<T> = {
  /** Só as letras com alguém, na ordem. */
  letras: readonly LetraAZ[];
  /** A pessoa da posição `i`; `undefined` enquanto não chegou. */
  item: (i: number) => T | undefined;
  /** A lista está mostrando de `de` até antes de `ate`: busque o que falta. Chamada quando o trecho para de mudar. */
  precisa?: (de: number, ate: number) => void;
};

export function fonteLocal<T>(itens: readonly T[], nomeDe: (item: T) => string): FonteAZ<T> {
  const ordem = new Intl.Collator("pt-BR", { numeric: true });
  const prontos = itens
    .map((item) => ({ item, letra: inicial(nomeDe(item)), nome: semAcento(nomeDe(item).trim()) }))
    .sort((a, b) => Number(a.letra === "#") - Number(b.letra === "#") || ordem.compare(a.letra, b.letra) || ordem.compare(a.nome, b.nome));
  const letras: LetraAZ[] = [];
  for (const { letra } of prontos) {
    const ultima = letras[letras.length - 1];
    if (ultima?.letra === letra) ultima.total++;
    else letras.push({ letra, total: 1 });
  }
  return { letras, item: (i) => prontos[i]?.item };
}

/** Onde cada letra começa: `inicio` é a posição da primeira pessoa; `topo` e `altura`, em pixels dentro da lista. */
export type BlocoAZ = LetraAZ & { inicio: number; topo: number; altura: number };

export function blocosAZ(letras: readonly LetraAZ[], altCabecalho: number, altLinha: number): BlocoAZ[] {
  let inicio = 0;
  let topo = 0;
  return letras
    .filter((l) => l.total > 0)
    .map((l) => {
      const bloco = { letra: l.letra, total: l.total, inicio, topo, altura: altCabecalho + l.total * altLinha };
      inicio += l.total;
      topo += bloco.altura;
      return bloco;
    });
}

/**
 * O que desenhar para a faixa de pixels `de`–`ate`: as letras que ela corta e, em cada uma, as linhas de `k0` até antes de
 * `k1`, com `sobra` linhas de folga de cada lado.
 */
export function trechoAZ(blocos: readonly BlocoAZ[], de: number, ate: number, altCabecalho: number, altLinha: number, sobra = 8) {
  const folga = sobra * altLinha;
  return blocos
    .filter((b) => b.topo + b.altura > de - folga && b.topo < ate + folga)
    .map((bloco) => {
      const primeira = bloco.topo + altCabecalho;
      return {
        bloco,
        k0: Math.min(bloco.total, Math.max(0, Math.floor((de - folga - primeira) / altLinha))),
        k1: Math.min(bloco.total, Math.max(0, Math.ceil((ate + folga - primeira) / altLinha))),
      };
    });
}

/** A letra que está na altura `y` da lista (antes dela, a primeira; depois, a última). */
export function letraEm(blocos: readonly BlocoAZ[], y: number): string {
  return (blocos.find((b) => y < b.topo + b.altura) ?? blocos[blocos.length - 1])?.letra ?? "";
}
