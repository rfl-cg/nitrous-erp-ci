// RV-04: indicador que desliza até o item atual (dock do computador e barra inferior do Modo vendedor; RV-06: abas).
// Só transform; o tamanho, quando muda, muda sem animar. Respeita a redução de movimento.

import { reduzMovimento } from "../lib/midia";

/** Valor de um token de movimento de `styles.css` (curva), com um padrão se o token não existir. */
export const curva = (token: string, padrao = "ease") => getComputedStyle(document.documentElement).getPropertyValue(token).trim() || padrao;

/**
 * Põe `ind` sobre `alvo`. Os dois precisam ter o mesmo `offsetParent` (o indicador fica em `left: 0; top: 0` dele).
 * Sem alvo, o indicador some. Com `animar`, desliza do lugar anterior (260 ms, `--ease-in-out`); a primeira colocação nunca anima.
 * `tamanho` copia a largura e a altura do alvo (itens de tamanhos diferentes); `"largura"` copia só a largura
 * (traço das abas) e, ao deslizar, sai da largura anterior por `scaleX` (o CSS põe `transform-origin` à esquerda).
 */
export function colocarIndicador(ind: HTMLElement | null, alvo: HTMLElement | null, animar: boolean, tamanho: boolean | "largura" = false) {
  if (!ind) return;
  if (!alvo || !alvo.offsetParent) {
    ind.style.opacity = "0";
    delete ind.dataset.pos;
    return;
  }
  // traço das abas (`"largura"`): fica no pé da barra (`bottom`); numa barra que quebra linha, sobe até o pé da aba
  const y = tamanho === "largura" ? alvo.offsetTop + alvo.offsetHeight - (alvo.offsetParent as HTMLElement).clientHeight : alvo.offsetTop;
  const pos = `translate(${alvo.offsetLeft}px, ${y}px)`;
  const antes = ind.dataset.pos;
  const largAntes = Number(ind.dataset.larg) || 0;
  const larg = alvo.offsetWidth;
  if (tamanho) {
    ind.style.width = `${larg}px`;
    if (tamanho === true) ind.style.height = `${alvo.offsetHeight}px`;
    ind.dataset.larg = String(larg);
  }
  ind.style.transform = pos;
  ind.style.opacity = "1";
  ind.dataset.pos = pos;
  const de = tamanho === "largura" && largAntes && larg && largAntes !== larg ? `${antes} scaleX(${largAntes / larg})` : antes;
  if (animar && antes && antes !== pos && !reduzMovimento()) ind.animate([{ transform: de }, { transform: pos }], { duration: 260, easing: curva("--ease-in-out", "ease-in-out") });
}
