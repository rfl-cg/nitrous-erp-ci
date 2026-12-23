import type { MouseEvent } from "react";

/**
 * Props do link do menu de seções (`.form-nav`) dos formulários longos: rola suave até a seção.
 * O `onMouseDown` impede o foco no clique/toque: o Chromium, ao focar um item de um menu `position: sticky`, rola a página
 * até a posição de layout dele (o topo) e cancela a rolagem suave que o clique acabou de pedir; o clique caía no topo da página.
 * O foco pelo teclado (Tab) segue como antes.
 */
export function linkSecao(id: string) {
  return {
    href: `#${id}`,
    onMouseDown: (e: MouseEvent) => e.preventDefault(),
    onClick: (e: MouseEvent) => (e.preventDefault(), document.getElementById(id)?.scrollIntoView({ behavior: "smooth" })),
  };
}
