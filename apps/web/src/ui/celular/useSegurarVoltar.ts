// Pedido que já saiu não se cancela: enquanto ele não responde, «voltar» e Esc não podem fechar a folha.
import { useEffect, useRef, useState } from "react";
import { useModoUI } from "../../shell/modo-ui";
import { useLayer } from "../layers";

/**
 * Enquanto `ativo`, uma camada por cima da folha absorve o «voltar» do aparelho e o Esc, e se arma de novo depois de cada
 * um (a mesma ideia de `useFecharComPergunta`, sem perguntar nada). Ponha o `ref` num `<span hidden>` dentro da folha.
 */
export function useSegurarVoltar(ativo: boolean) {
  const toque = useModoUI() !== "desktop";
  const ref = useRef<HTMLSpanElement>(null);
  const [pausa, setPausa] = useState(false);
  useLayer(ativo && !pausa, ref, () => setPausa(true), false, toque);
  useEffect(() => {
    if (pausa) setPausa(false);
  }, [pausa]);
  return ref;
}
