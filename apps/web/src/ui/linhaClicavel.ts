import type { KeyboardEvent, MouseEvent } from "react";
import { abrirNovaAba } from "../lib/novaAba.ts";

/**
 * Linha de lista (`<tr>`) que abre o registro: mouse, toque e teclado (WCAG 2.1.1, A11Y-03).
 * Uso: `<tr {...linhaClicavel(() => abrir(id))}>`.
 *
 * Mantém o papel `row` da linha de propósito: trocar por `link`/`button` tiraria as células da tabela para o
 * leitor de tela. Quem usa só o teclado chega com Tab e abre com Enter ou Espaço; o foco visível vem do
 * `:focus-visible` global (styles.css), então com o mouse a aparência não muda.
 * Clique ou tecla vindos de controle interno (`a`, `button`, `input`, `select`, `textarea`, `label`, `.pop`)
 * ou de qualquer elemento com `data-nao-abre` não abrem a linha.
 */
export const IGNORA_NA_LINHA = "a,button,input,select,textarea,label,.pop,[data-nao-abre]";

/**
 * O evento não deve abrir a linha? Sim quando vem de um controle da própria linha ou de fora dela: menu em portal
 * (Popover, `createPortal`) borbulha pelo React até a linha, mas o alvo não está dentro do `<tr>`.
 */
export function vemDeControleInterno(alvo: EventTarget | null, linha: Element, ignora = IGNORA_NA_LINHA): boolean {
  const t = alvo as Element | null;
  if (!t || !linha.contains(t)) return true;
  const el = t.closest?.(ignora);
  return !!el && el !== linha && linha.contains(el);
}

/** Clique que o navegador trata como «abrir em nova aba»: Ctrl, Cmd ou botão do meio. */
export const ehNovaAba = (e: { button: number; ctrlKey: boolean; metaKey: boolean }) => e.button === 1 || e.ctrlKey || e.metaKey;

export type OpcoesLinha = {
  /** Endereço do registro (A11Y-04). A célula principal leva um `<LinkLinha href>` com ele; na linha, Ctrl/Cmd+clique e o botão do meio abrem em nova aba e não disparam `aoAbrir`. */
  href?: string;
  /** Seletor próprio no lugar do padrão (use só se a tela tiver outro controle interno). */
  ignora?: string;
  /** O navegador bloqueou a janela (Ctrl/Cmd+clique, botão do meio). Sem ele, vale o padrão de `abrirNovaAba` (abre na mesma aba); passe `avisoPopupBloqueado(toast)` para avisar e ficar na tela (DUP-169). */
  seBloqueada?: (url: string) => void;
};

/** `opcoes`: `{ href, ignora }`. Uma string vale como `ignora` (forma antiga). */
export function linhaClicavel(aoAbrir: () => void, opcoes: OpcoesLinha | string = {}) {
  const { href, ignora = IGNORA_NA_LINHA, seBloqueada } = typeof opcoes === "string" ? { ignora: opcoes } : opcoes;
  const novaAba = () => href && abrirNovaAba(href, { seBloqueada });
  return {
    tabIndex: 0,
    onClick: (e: MouseEvent<HTMLElement>) => {
      if (vemDeControleInterno(e.target, e.currentTarget, ignora)) return;
      if (href && ehNovaAba(e)) return novaAba();
      aoAbrir();
    },
    onAuxClick: (e: MouseEvent<HTMLElement>) => {
      if (!href || e.button !== 1 || vemDeControleInterno(e.target, e.currentTarget, ignora)) return;
      novaAba();
    },
    onKeyDown: (e: KeyboardEvent<HTMLElement>) => {
      if (e.key !== "Enter" && e.key !== " ") return;
      if (e.repeat || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey || e.defaultPrevented) return;
      if (vemDeControleInterno(e.target, e.currentTarget, ignora)) return;
      e.preventDefault(); // Espaço não rola a página
      aoAbrir();
    },
  };
}
