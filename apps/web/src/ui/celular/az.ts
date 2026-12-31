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

export function blocosAZ(letras: readonly LetraAZ[], altCabecalho: number, altLinha: number, medidas?: ReadonlyMap<number, number>): BlocoAZ[] {
  const ativos = letras.filter((l) => l.total > 0);
  const deltas = new Array<number>(ativos.length).fill(0);
  if (medidas && medidas.size > 0 && ativos.length > 0) {
    const inicios: number[] = [];
    let acc = 0;
    for (const l of ativos) {
      inicios.push(acc);
      acc += l.total;
    }
    for (const [idx, h] of medidas) {
      if (idx < 0 || idx >= acc) continue;
      let b = inicios.length - 1;
      while (b > 0 && idx < inicios[b]) b--;
      deltas[b] += h - altLinha;
    }
  }
  let inicio = 0;
  let topo = 0;
  return ativos.map((l, bi) => {
    const bloco = { letra: l.letra, total: l.total, inicio, topo, altura: altCabecalho + l.total * altLinha + deltas[bi] };
    inicio += l.total;
    topo += bloco.altura;
    return bloco;
  });
}

/**
 * O que desenhar para a faixa de pixels `de`–`ate`: as letras que ela corta e, em cada uma, as linhas de `k0` até antes de
 * `k1`, com `sobra` linhas de folga de cada lado, mais o espaço reservado `acima` e `abaixo` das linhas desenhadas.
 */
export function trechoAZ(blocos: readonly BlocoAZ[], de: number, ate: number, altCabecalho: number, altLinha: number, sobra = 8, medidas?: ReadonlyMap<number, number>) {
  const folga = sobra * altLinha;
  return blocos
    .filter((b) => b.topo + b.altura > de - folga && b.topo < ate + folga)
    .map((bloco) => {
      const primeira = bloco.topo + altCabecalho;
      const altLista = Math.max(0, bloco.altura - altCabecalho);
      const fim = bloco.inicio + bloco.total;
      const locais: [number, number][] = [];
      if (medidas && medidas.size > 0) {
        for (const [idx, h] of medidas) {
          if (idx >= bloco.inicio && idx < fim) locais.push([idx - bloco.inicio, h - altLinha]);
        }
      }
      if (!locais.length) {
        const k0 = Math.min(bloco.total, Math.max(0, Math.floor((de - folga - primeira) / altLinha)));
        const k1 = Math.min(bloco.total, Math.max(0, Math.ceil((ate + folga - primeira) / altLinha)));
        return { bloco, k0, k1, acima: k0 * altLinha, abaixo: Math.max(0, (bloco.total - k1) * altLinha) };
      }
      locais.sort((a, b) => a[0] - b[0]);
      const topoDe = (k: number) => {
        let y = k * altLinha;
        for (let i = 0; i < locais.length && locais[i][0] < k; i++) y += locais[i][1];
        return y;
      };
      const alvoInicio = de - folga - primeira;
      const alvoFim = ate + folga - primeira;
      let lo = 0;
      let hi = bloco.total;
      while (lo < hi) {
        const mid = (lo + hi + 1) >> 1;
        if (topoDe(mid) <= alvoInicio) lo = mid;
        else hi = mid - 1;
      }
      const k0 = alvoInicio <= 0 ? 0 : lo;
      lo = k0;
      hi = bloco.total;
      while (lo < hi) {
        const mid = (lo + hi) >> 1;
        if (topoDe(mid) >= alvoFim) hi = mid;
        else lo = mid + 1;
      }
      const k1 = lo;
      const acima = topoDe(k0);
      const abaixo = Math.max(0, altLista - topoDe(k1));
      return { bloco, k0, k1, acima, abaixo };
    });
}

/** A letra que está na altura `y` da lista (antes dela, a primeira; depois, a última). */
export function letraEm(blocos: readonly BlocoAZ[], y: number): string {
  return (blocos.find((b) => y < b.topo + b.altura) ?? blocos[blocos.length - 1])?.letra ?? "";
}
