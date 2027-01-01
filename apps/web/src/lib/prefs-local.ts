import { useCallback, useEffect, useState, type SetStateAction } from "react";
import { gravarJson, lerJson } from "./armazenamento.ts";

/**
 * ROB-15: preferências guardadas neste navegador (colunas escolhidas das listas) num lugar só.
 * Ler e gravar nunca lançam: armazenamento bloqueado (aba privada, política da empresa), JSON corrompido ou valor de
 * outro formato caem no padrão, e a tela abre normalmente. O formato guardado é o `JSON.stringify` do valor, o mesmo de
 * antes, então quem já escolheu colunas não perde a escolha. Lê e grava por `lib/armazenamento.ts` (DUP-84).
 */
export function lerPref<T>(chave: string, padrao: T, valida?: (v: unknown) => v is T): T {
  return lerJson("local", chave, padrao, valida);
}

/** Validador de «lista de textos» (colunas escolhidas): valor de outro formato cai no padrão. */
export const ehListaTexto = (v: unknown): v is string[] => Array.isArray(v) && v.every((x) => typeof x === "string");

export function gravarPref(chave: string, valor: unknown): void {
  gravarJson("local", chave, valor); // armazenamento bloqueado ou cheio: a escolha vale só nesta tela
}

/** Como `useState`, mas guardado no navegador. Relê quando a **chave** muda (sem gravar o valor da chave antiga na nova). */
export function usePrefLocal<T>(chave: string, padrao: T, valida?: (v: unknown) => v is T): [T, (v: SetStateAction<T>) => void] {
  const [estado, setEstado] = useState(() => ({ chave, valor: lerPref(chave, padrao, valida) }));
  // Troca de chave durante a renderização: o valor passa a ser o da chave nova, sem um quadro com o da antiga.
  const atual = estado.chave === chave ? estado : { chave, valor: lerPref(chave, padrao, valida) };
  if (atual !== estado) setEstado(atual);
  const valor = atual.valor;
  useEffect(() => gravarPref(chave, valor), [chave, valor]);
  const mudar = useCallback((v: SetStateAction<T>) => {
    setEstado((e) => {
      const base = e.chave === chave ? e.valor : lerPref(chave, padrao, valida);
      return { chave, valor: typeof v === "function" ? (v as (x: T) => T)(base) : v };
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps -- padrao e valida chegam novos a cada render; a função só muda com a chave
  }, [chave]);
  return [valor, mudar];
}
