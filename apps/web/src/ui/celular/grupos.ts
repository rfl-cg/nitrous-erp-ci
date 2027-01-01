// Agrupamento das linhas da ListaCelular (por data, por letra, por situação), com o total de cada grupo.
// Puro, sem React nem DOM (`apps/web/tests/celular-grupos.test.mjs`). O dinheiro é somado em centavos.
import { paraCentavos } from "@nitrous/numeros";
import { semAcento } from "../../lib/texto.ts"; // ".ts" explícito: os testes rodam direto no Node

export type Grupo<T> = {
  chave: string;
  titulo: string;
  /** Soma do grupo; fica de fora quando não há `valorDe` ou quando o grupo ainda pode receber linhas da próxima página. */
  total?: number;
  itens: T[];
};

export type OpcoesGrupo<T> = {
  chaveDe: (item: T) => string;
  tituloDe: (chave: string) => string;
  /** Valor de cada linha (número ou texto decimal da API). Sem isto, o grupo não mostra total. */
  valorDe?: (item: T) => number | string;
  /** Há mais páginas: o último grupo pode estar incompleto, então o total dele não é mostrado. */
  incompleto?: boolean;
};

/** Soma em centavos para o total não acumular erro de ponto flutuante; valor que não é número conta zero. */
export function somar<T>(itens: readonly T[], valorDe: (item: T) => number | string): number {
  return itens.reduce((s, i) => s + paraCentavos(Number(valorDe(i)) || 0), 0) / 100;
}

/** Agrupa preservando a ordem em que a lista veio (a ordenação é de quem busca). */
export function agrupar<T>(itens: readonly T[], { chaveDe, tituloDe, valorDe, incompleto }: OpcoesGrupo<T>): Grupo<T>[] {
  const porChave = new Map<string, T[]>();
  for (const item of itens) {
    const chave = chaveDe(item);
    const lista = porChave.get(chave);
    if (lista) lista.push(item);
    else porChave.set(chave, [item]);
  }
  // o grupo da última linha carregada é o que a próxima página pode continuar
  const aberto = incompleto && itens.length ? chaveDe(itens[itens.length - 1]) : undefined;
  return [...porChave].map(([chave, doGrupo]) => ({
    chave,
    titulo: tituloDe(chave),
    ...(valorDe && chave !== aberto ? { total: somar(doGrupo, valorDe) } : {}),
    itens: doGrupo,
  }));
}

/** A inicial de um nome para a lista em ordem de agenda (sem acento); o que não começa por letra fica em «#». */
export function inicial(nome: string): string {
  const letra = semAcento(nome.trim()).charAt(0);
  return /[a-z]/.test(letra) ? letra.toUpperCase() : "#";
}
