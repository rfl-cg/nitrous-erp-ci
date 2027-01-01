import { useSyncExternalStore } from "react";
import { criarArmazem } from "../lib/store-externo.ts";
import { CONSULTA_MOUSE } from "../lib/midia.ts";
import { assinarTamanho, LARGURA_CELULAR, larguraEfetiva, reavaliarTamanho, zoomAtual } from "../lib/tamanho-tela.ts";

/**
 * Modo da interface, escrito em `<html data-ui>`. O CSS de toque (`mobile.css`) só vale sob `celular` e `tablet`;
 * `desktop` continua com o CSS de sempre.
 * - celular: largura < 768 px, com qualquer ponteiro (inclui janela estreita de computador);
 * - tablet: ponteiro principal grosso (toque) e largura de 768 a 1366 px;
 * - desktop: o resto (mouse, ou tela larga).
 * Com «Tamanho da tela» diferente de 100% (A-01), a largura que conta é a efetiva (largura da janela ÷ zoom): a 150%, uma janela
 * de 1000 px é um «celular» de 667 px e a interface reorganiza como lá.
 * O mesmo cálculo roda no script inline do `index.html`, para não piscar na primeira pintura: mantenha os dois iguais.
 */
export type ModoUI = "desktop" | "tablet" | "celular";

const Q_CELULAR = `(max-width: ${LARGURA_CELULAR - 1}px)`;
const Q_TABLET = "(max-width: 1366px)";
const Q_TOQUE = "(pointer: coarse)";

const lerModo = (): ModoUI => {
  if (typeof window === "undefined") return "desktop";
  const m = window.matchMedia;
  if (zoomAtual() !== 1) {
    const l = larguraEfetiva();
    if (l < LARGURA_CELULAR) return "celular";
    return m(Q_TOQUE).matches && l <= 1366 ? "tablet" : "desktop";
  }
  if (m(Q_CELULAR).matches) return "celular";
  return m(Q_TOQUE).matches && m(Q_TABLET).matches ? "tablet" : "desktop";
};

export const temMouse = () => window.matchMedia(CONSULTA_MOUSE).matches;

const armazem = criarArmazem<ModoUI>("desktop");
let iniciado = false;

const atualizar = () => {
  const novo = lerModo();
  document.documentElement.dataset.ui = novo;
  armazem.definir(novo);
};

/** Liga a detecção (uma vez): escreve `html[data-ui]` e reage a rotação, redimensionar e troca de ponteiro. */
export function iniciarModoUI() {
  if (iniciado || typeof window === "undefined") return;
  iniciado = true;
  armazem.definir(lerModo(), { silencioso: true });
  document.documentElement.dataset.ui = armazem.obter();
  for (const q of [Q_CELULAR, Q_TABLET, Q_TOQUE]) window.matchMedia(q).addEventListener("change", atualizar);
  // o zoom é reavaliado antes do modo: na ordem inversa, a borda dos 960 px mostraria um instante de celular e remontaria a tela
  window.addEventListener("resize", reavaliarTamanho);
  window.addEventListener("resize", atualizar);
  window.addEventListener("orientationchange", atualizar);
  assinarTamanho(atualizar);
}

const assinar = (f: () => void) => {
  iniciarModoUI();
  return armazem.assinar(f);
};
/** Avisa quando o modo muda, fora do React (a barra de salvar e o teclado refazem as medidas da janela: ui/viewport-formulario.ts). */
export const assinarModoUI = assinar;

// Fica com `useSyncExternalStore` direto: antes de `iniciarModoUI` o snapshot é calculado na hora (`lerModo`), e o do servidor é «desktop».
/** O modo neste instante, sem assinar: na desmontagem de uma vista, diz se ela sai por troca de modo (rotação). */
export const modoUIAgora = (): ModoUI => (iniciado ? armazem.obter() : lerModo());
/** Modo atual da interface; re-renderiza quando ele muda (rotação, redimensionar, janela estreita). */
export function useModoUI(): ModoUI {
  return useSyncExternalStore(assinar, () => (iniciado ? armazem.obter() : lerModo()), () => "desktop");
}
