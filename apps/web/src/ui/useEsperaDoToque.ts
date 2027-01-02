// A proteção contra o toque duplo, numa fonte só: o rodapé de tarefa do celular e a confirmação pedida com `protegido`.
import { useEffect, useState } from "react";

/** Quanto o botão recém-aparecido espera antes de aceitar o toque. */
const ESPERA_DO_TOQUE_MS = 500;

/**
 * `true` logo depois de o alvo aparecer ou de `chave` mudar (outra ação no mesmo lugar): o segundo toque de quem tocou duas
 * vezes não pode cair no que acabou de surgir. `null` desliga.
 */
export function useEsperaDoToque(chave: string | null) {
  const [vista, setVista] = useState(chave);
  const [livre, setLivre] = useState(false);
  if (vista !== chave) {
    setVista(chave);
    setLivre(false);
  }
  useEffect(() => {
    if (livre || vista === null) return;
    const t = window.setTimeout(() => setLivre(true), ESPERA_DO_TOQUE_MS);
    return () => window.clearTimeout(t);
  }, [vista, livre]);
  return chave !== null && (!livre || vista !== chave);
}
