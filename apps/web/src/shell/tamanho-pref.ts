// A-01: preferência «Tamanho da tela», salva na conta pela RV-09 (chave `tamanho_tela`). O motor do zoom está em lib/tamanho-tela.ts.
import { useCallback, useEffect, useSyncExternalStore } from "react";
import { assinarTamanho, aplicarTamanho, cabe, ehTamanho, guardarDica, TAMANHO_PADRAO, tamanhoEfetivo, vizinho, zoomAtual, type Tamanho } from "../lib/tamanho-tela";
import { usePreferenciaUI } from "../lib/preferencias-ui";
import { useMe } from "../lib/session";

const PADRAO = { percentual: TAMANHO_PADRAO };

/** Tamanho pedido (o salvo na conta), o que vale neste aparelho (limitado pela largura) e como mudar. Chame uma vez, no Shell (aplica o zoom). */
export function useTamanhoTela() {
  const logado = !!useMe().data;
  const [pref, definirPref, restaurar] = usePreferenciaUI("tamanho_tela", PADRAO);
  const pedido: Tamanho = ehTamanho(pref.percentual) ? pref.percentual : TAMANHO_PADRAO;
  useSyncExternalStore(assinarTamanho, zoomAtual); // re-renderiza quando o zoom efetivo muda (rotação, janela)
  useEffect(() => {
    // sem sessão, vale a dica da primeira pintura; com a pessoa conhecida, vale o que está na conta
    if (!logado) return;
    aplicarTamanho(pedido);
    guardarDica(pedido);
    // a janela mudou de largura: o que cabe muda
    const reaplicar = () => aplicarTamanho(pedido);
    window.addEventListener("resize", reaplicar);
    return () => window.removeEventListener("resize", reaplicar);
  }, [logado, pedido]);
  const definir = useCallback((t: Tamanho) => (t === TAMANHO_PADRAO ? restaurar() : definirPref({ percentual: t })), [definirPref, restaurar]);
  const largura = typeof window === "undefined" ? 1280 : window.innerWidth;
  const efetivo = tamanhoEfetivo(pedido, largura);
  return {
    pedido,
    efetivo,
    definir,
    cabe: (t: Tamanho) => cabe(t, largura),
    /** Atalhos: o vizinho do tamanho que vale agora (se o salvo não cabe aqui, parte do que cabe). */
    passo: (dir: 1 | -1) => vizinho(efetivo, dir, largura),
  };
}
