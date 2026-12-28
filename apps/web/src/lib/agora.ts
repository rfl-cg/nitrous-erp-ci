import { useEffect, useRef, useState } from "react";

/** Núcleo do relógio: chama `aplicar(Date.now())` a cada `ms` e devolve a parada (um só `setInterval`). Testado em node com relógio falso. */
export function iniciarRelogio(ms: number, aplicar: (agora: number) => void): () => void {
  const t = setInterval(() => aplicar(Date.now()), ms);
  return () => clearInterval(t);
}

/**
 * Chama `fazer` quando `Date.now()` passar de `fim`: um temporizador que dispare antes se rearma. A função devolvida confere de novo na
 * hora (aba que volta a ficar visível) e, vencido o prazo, chama `fazer` outra vez.
 */
export function noPrazo(fim: number, fazer: () => void): () => void {
  let relogio: ReturnType<typeof setTimeout> | undefined;
  const conferir = () => {
    clearTimeout(relogio);
    const falta = fim - Date.now();
    if (falta > 0) relogio = setTimeout(conferir, falta);
    else fazer();
  };
  conferir();
  return conferir;
}

/**
 * `Date.now()` que se atualiza a cada `ms` (contagem regressiva, «agora» da agenda). Um intervalo por montagem, limpo ao desmontar;
 * `ativo=false` não roda (e, ao voltar a `true`, já corrige o valor antigo antes do primeiro tique).
 */
export function useAgora(ms = 1000, ativo = true): number {
  const [agora, setAgora] = useState(Date.now);
  const estavaAtivo = useRef(ativo);
  useEffect(() => {
    if (!ativo) {
      estavaAtivo.current = false;
      return;
    }
    if (!estavaAtivo.current) {
      estavaAtivo.current = true;
      setAgora(Date.now());
    }
    return iniciarRelogio(ms, setAgora);
  }, [ms, ativo]);
  return agora;
}
