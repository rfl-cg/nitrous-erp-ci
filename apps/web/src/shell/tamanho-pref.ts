// A-01: preferência «Tamanho da tela», salva na conta pela RV-09 (chave `tamanho_tela`). O motor do zoom está em lib/tamanho-tela.ts.
// Chave ausente = «Automático» (TAMANHO-62): o tamanho vem do aparelho; escolher um valor, inclusive 100%, grava.
import { useCallback, useEffect, useSyncExternalStore } from "react";
import { assinarTamanho, AUTOMATICO, cabe, definirEscolhaDaConta, ehTamanho, guardarDica, resolver, TAMANHO_PADRAO, tamanhoAutomatico, tamanhoNaJanela, vizinho, zoomAtual, type Escolha, type Tamanho } from "../lib/tamanho-tela";
import { usePreferenciaUI, type PreferenciasUI } from "../lib/preferencias-ui";
import { useMe } from "../lib/session";

// valor só daqui, para a chave ausente: nunca é gravado (o esquema do servidor não o aceita)
const SEM_ESCOLHA = { percentual: AUTOMATICO } as unknown as NonNullable<PreferenciasUI["tamanho_tela"]>;

const assinarJanela = (aviso: () => void) => {
  window.addEventListener("resize", aviso);
  return () => window.removeEventListener("resize", aviso);
};

/** A escolha salva na conta, o que vale neste aparelho (limitado pela largura) e como mudar. Chame uma vez, no Shell (aplica o zoom). */
export function useTamanhoTela() {
  const logado = !!useMe().data;
  const [pref, definirPref, restaurar] = usePreferenciaUI("tamanho_tela", SEM_ESCOLHA);
  const escolha: Escolha = ehTamanho(pref.percentual) ? pref.percentual : AUTOMATICO;
  useSyncExternalStore(assinarTamanho, zoomAtual); // re-renderiza quando o zoom efetivo muda (rotação, janela)
  useEffect(() => {
    // sem sessão, vale a dica da primeira pintura; com a pessoa conhecida, vale o que está na conta
    if (!logado) return;
    definirEscolhaDaConta(escolha); // ao redimensionar, quem reaplica é o motor (shell/modo-ui.ts)
    guardarDica(escolha);
    return () => definirEscolhaDaConta(null);
  }, [logado, escolha]);
  // o automático depende da largura da janela, mesmo quando o zoom não muda (há um tamanho escolhido)
  const automatico = useSyncExternalStore(assinarJanela, () => tamanhoAutomatico(), () => TAMANHO_PADRAO);
  const definir = useCallback((e: Escolha) => (e === AUTOMATICO ? restaurar() : definirPref({ percentual: e })), [definirPref, restaurar]);
  const largura = typeof window === "undefined" ? 1280 : window.innerWidth;
  const efetivo = tamanhoNaJanela(resolver(escolha), largura);
  return {
    escolha,
    efetivo,
    /** O tamanho que o «Automático» dá nesta tela. */
    automatico,
    definir,
    cabe: (t: Escolha) => t === AUTOMATICO || cabe(t, largura),
    /** Atalhos: o vizinho do tamanho que vale agora (se o salvo não cabe aqui, parte do que cabe). */
    passo: (dir: 1 | -1): Tamanho => vizinho(efetivo, dir, largura),
  };
}

export type TamanhoTela = ReturnType<typeof useTamanhoTela>;
