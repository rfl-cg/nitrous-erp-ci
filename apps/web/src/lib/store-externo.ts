// DUP-27: o «armazém externo» único do web. Antes, 11 módulos repetiam à mão `const ouvintes = new Set`, `assinar`, `ouvintes.forEach(f => f())`
// e o `useSyncExternalStore`. Aqui ficam as duas peças:
//  - `criarAvisos()`: só a lista de ouvintes (para quem avisa «mudou» e não guarda valor, ou guarda o valor por conta própria);
//  - `criarArmazem(inicial)`: um valor + avisos, com o hook `useArmazem`.
// A persistência (localStorage etc.) NÃO mora aqui: continua no módulo dono do estado (DUP-07).
import { useSyncExternalStore } from "react";

export type Ouvinte = () => void;

/** Lista de ouvintes: `assinar` devolve quem cancela; `avisar` chama todos (a ordem é a de inscrição). */
export function criarAvisos() {
  const ouvintes = new Set<Ouvinte>();
  return {
    assinar(f: Ouvinte): () => void {
      ouvintes.add(f);
      return () => void ouvintes.delete(f);
    },
    avisar() {
      ouvintes.forEach((f) => f());
    },
    /** Quantos ouvintes estão ligados agora. */
    tamanho: () => ouvintes.size,
  };
}

export type OpcoesArmazem<T> = {
  /** Quando devolve verdadeiro, o valor novo é tratado como igual ao atual: nada muda e ninguém é avisado. Padrão: `Object.is`. */
  igual?: (a: T, b: T) => boolean;
};

export type Armazem<T> = {
  /** O valor atual. É o snapshot do `useSyncExternalStore`: a mesma referência até o valor mudar. */
  obter: () => T;
  /** Troca o valor (ou calcula do atual) e avisa, salvo se `igual` disser que não mudou. `silencioso` troca sem avisar. */
  definir: (novo: T | ((atual: T) => T), opcoes?: { silencioso?: boolean }) => void;
  /** Para valor objeto: `definir({ ...atual, ...parcial })`. */
  mesclar: (parcial: Partial<T>) => void;
  assinar: (f: Ouvinte) => () => void;
};

export function criarArmazem<T>(inicial: T, { igual = Object.is }: OpcoesArmazem<T> = {}): Armazem<T> {
  let valor = inicial;
  const avisos = criarAvisos();
  const obter = () => valor;
  const definir: Armazem<T>["definir"] = (novo, opcoes) => {
    // um valor que é função é tratado como atualizador `(atual) => novo` (não guarde função como estado)
    const proximo = typeof novo === "function" ? (novo as (atual: T) => T)(valor) : novo;
    if (igual(valor, proximo)) return;
    valor = proximo;
    if (!opcoes?.silencioso) avisos.avisar();
  };
  return { obter, definir, mesclar: (parcial) => definir((atual) => ({ ...atual, ...parcial })), assinar: avisos.assinar };
}

/** Lê o armazém e re-renderiza quando muda (o snapshot é a mesma referência até o valor mudar). */
export const useArmazem = <T>(armazem: Armazem<T>): T => useSyncExternalStore(armazem.assinar, armazem.obter, armazem.obter);
