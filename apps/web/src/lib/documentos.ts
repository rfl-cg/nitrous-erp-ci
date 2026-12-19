import { abrirNovaAba } from "./novaAba.ts";
export type AcaoDocumento = { imprimir?: () => void; texto?: string; whatsapp?: string; arquivo?: File; arquivos?: File[]; aoFechar?: () => void };
export const modoToque = () => document.documentElement.dataset.ui !== "desktop";

export function escolherDocumento(acao: AcaoDocumento) {
  window.dispatchEvent(new CustomEvent<AcaoDocumento>("documento-acoes", { detail: acao }));
}

/** `seBloqueada` (DUP-169): quando o navegador bloqueia a janela de `url`. Sem ele, a pessoa vai para a URL; use `avisoPopupBloqueado(toast)` para avisar e ficar. */
export function imprimirDocumento(url?: string, aoFechar?: () => void, seBloqueada?: () => void) {
  const imprimir = () => url ? abrirNovaAba(url, { seBloqueada }) : window.print();
  if (modoToque() && !url) escolherDocumento({ imprimir, aoFechar });
  else { imprimir(); aoFechar?.(); }
}
