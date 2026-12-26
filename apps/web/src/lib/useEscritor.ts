import { useState } from "react";
import { criarEscritor, type Escritor } from "./auto-consulta.ts";

/**
 * O `criarEscritor` de um formulário em React (sem import da API: o console também usa). `ref` aponta para os campos como estão; `gravar` os
 * muda no estado. A mudança vale na hora no `ref`, para o desfazer e o preencher seguintes enxergarem.
 */
export function useEscritor<T extends object>(ref: { current: T | null | undefined }, gravar: (mudancas: Partial<T>) => void): Escritor {
  const [caixa] = useState(() => ({ gravar }));
  caixa.gravar = gravar;
  const [escritor] = useState(() =>
    criarEscritor(
      () => (ref.current ?? {}) as Record<string, unknown>,
      (m) => {
        if (ref.current) ref.current = { ...ref.current, ...m };
        caixa.gravar(m as Partial<T>);
      },
    ),
  );
  return escritor;
}
