// Busca enquanto se digita (sugestoes-63), sem React: espera a pausa, cancela a consulta anterior e nunca deixa uma resposta
// antiga passar por cima da nova. O gancho é `lib/useSugestoes.ts`.

export const PAUSA_DA_BUSCA = 200;

export type BuscaAtrasada = {
  /** Cancela a consulta anterior e agenda a de `q`. */
  pedir(q: string): void;
  /** Descarta a consulta agendada ou em voo: nada mais é entregue. */
  cancelar(): void;
};

export function criarBuscaAtrasada<T>({ buscar, aoResultado, aoErro, ms = PAUSA_DA_BUSCA }: {
  buscar: (q: string, sinal: AbortSignal) => Promise<T>;
  aoResultado: (resultado: T, q: string) => void;
  aoErro: (erro: unknown, q: string) => void;
  ms?: number;
}): BuscaAtrasada {
  let vez = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let controle: AbortController | undefined;
  const cancelar = () => {
    vez++;
    clearTimeout(timer);
    controle?.abort();
    controle = undefined;
  };
  return {
    pedir(q) {
      cancelar();
      const minha = vez;
      timer = setTimeout(() => {
        controle = new AbortController();
        buscar(q, controle.signal).then(
          (r) => { if (minha === vez) aoResultado(r, q); },
          (e: unknown) => { if (minha === vez) aoErro(e, q); },
        );
      }, ms);
    },
    cancelar,
  };
}
