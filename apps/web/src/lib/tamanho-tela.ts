// A-01: «Tamanho da tela», o zoom da interface salvo na conta (acessibilidade para quem não lê o tamanho padrão).
// Decisão e motivos em docs/DESIGN-UI.md («Tamanho da tela»). Resumo:
// - o zoom é a propriedade CSS `zoom` no <html>: texto, botões, ícones, espaços e SVG crescem juntos, inclusive o que é px escrito no código;
// - o zoom NÃO muda as media queries nem as unidades vh/vw. Por isso: (1) o PostCSS do vite.config troca `Nvh`/`Nvw` por `calc(N * var(--vh))`;
//   (2) aqui as media queries de largura/altura em px são reescritas (× zoom) com `mediaText`, para o layout reorganizar pela largura
//   efetiva (a mesma regra do Reflow, WCAG 1.4.10): a 150%, uma janela de 1140 px vale como 760 px;
// - coordenadas de ponteiro e `getBoundingClientRect` vêm em px da tela: quem as escreve de volta em `style` divide por `zoomAtual()` (`emCss`).
// Em 100% nada disto age (sem `zoom`, sem reescrita de media query).

import { criarAvisos } from "./store-externo.ts";
import { apagar, gravar } from "./armazenamento.ts";

export const TAMANHOS = [90, 100, 110, 125, 150, 175] as const;
export type Tamanho = (typeof TAMANHOS)[number];
export const TAMANHO_PADRAO: Tamanho = 100;
/** Largura efetiva mínima (px de CSS) que a interface precisa ter: o piso do Reflow (WCAG 1.4.10). Abaixo disso o zoom é limitado. */
export const LARGURA_MINIMA = 320;
/** Dica de primeira pintura (script inline do index.html lê esta chave): o valor certo vem da conta. */
export const CHAVE_DICA = "nitrous:tamanho-tela";

export const ehTamanho = (n: unknown): n is Tamanho => TAMANHOS.includes(n as Tamanho);

/** Maior tamanho que cabe: a largura efetiva (largura ÷ zoom) não pode passar abaixo de `LARGURA_MINIMA`. */
export function tamanhoEfetivo(pedido: number, largura: number): Tamanho {
  const alvo = ehTamanho(pedido) ? pedido : TAMANHO_PADRAO;
  const cabem = TAMANHOS.filter((t) => t <= alvo && (largura * 100) / t >= LARGURA_MINIMA);
  return cabem.length ? cabem[cabem.length - 1] : TAMANHOS[0];
}
export const cabe = (t: Tamanho, largura: number) => t <= TAMANHO_PADRAO || (largura * 100) / t >= LARGURA_MINIMA;

/** Passo para o atalho: o vizinho na lista (`dir` = 1 aumenta, -1 diminui), pulando o que não cabe. */
export function vizinho(atual: Tamanho, dir: 1 | -1, largura: number): Tamanho {
  const i = TAMANHOS.indexOf(atual);
  for (let j = i + dir; j >= 0 && j < TAMANHOS.length; j += dir) if (cabe(TAMANHOS[j], largura)) return TAMANHOS[j];
  return atual;
}

// o script do index.html já pôs o zoom da dica antes da primeira pintura: parte dele
let zoom = typeof document === "undefined" ? 1 : (Number(document.documentElement.dataset.zoom) || 100) / 100;
const avisos = criarAvisos();

/** Fator aplicado agora (1 = 100%). */
export const zoomAtual = () => zoom;
/** Pixels da tela (ponteiro, getBoundingClientRect) → px de CSS dentro do zoom. */
export const emCss = (px: number) => px / zoom;
/** Largura da janela em px de CSS efetivos: é com ela que as media queries e o modo da interface decidem. */
export const larguraEfetiva = () => window.innerWidth / zoom;
export const assinarTamanho = avisos.assinar;

/** Aplica o tamanho pedido (já limitado pela largura da janela). Idempotente. */
export function aplicarTamanho(novoPedido: number) {
  const z = tamanhoEfetivo(novoPedido, window.innerWidth) / 100;
  if (z === zoom) return;
  zoom = z;
  const raiz = document.documentElement;
  if (z === 1) {
    raiz.style.removeProperty("zoom");
    raiz.style.removeProperty("--z");
    delete raiz.dataset.zoom;
  } else {
    raiz.style.setProperty("zoom", String(z));
    raiz.style.setProperty("--z", String(z));
    raiz.dataset.zoom = String(Math.round(z * 100)); // guarda-arred: zoom em %, não é dinheiro
  }
  // as media queries de largura/altura são reescritas pelo script do index.html (também antes da primeira pintura)
  (window as unknown as { __nitrousMedia?: (z: number) => void }).__nitrousMedia?.(z);
  avisos.avisar();
}

/** Guarda o valor da conta como dica da próxima primeira pintura. */
export function guardarDica(t: Tamanho) {
  if (t === TAMANHO_PADRAO) apagar("local", CHAVE_DICA);
  else gravar("local", CHAVE_DICA, String(t));
}
