import { abrirNovaAba } from "./novaAba.ts";
export type AcaoDocumento = { imprimir?: () => void; texto?: string; whatsapp?: string; arquivo?: File; arquivos?: File[]; aoFechar?: () => void };
export const modoToque = () => document.documentElement.dataset.ui !== "desktop";

export function escolherDocumento(acao: AcaoDocumento) {
  window.dispatchEvent(new CustomEvent<AcaoDocumento>("documento-acoes", { detail: acao }));
}

/** `seBloqueada` (DUP-169): quando o navegador bloqueia a janela de `url`. Sem ele, a pessoa vai para a URL; use `avisoPopupBloqueado(toast)` para avisar e ficar. */
export function imprimirDocumento(url?: string, aoFechar?: () => void, seBloqueada?: () => void) {
  if (!url) return imprimirOuEscolher(() => ({}), aoFechar);
  abrirNovaAba(url, { seBloqueada });
  aoFechar?.();
}

/** Monta o arquivo ou link só no toque. No computador imprime a página atual. */
export function imprimirOuEscolher(acoes: () => Omit<AcaoDocumento, "imprimir" | "aoFechar">, aoFechar?: () => void) {
  const imprimir = () => window.print();
  if (modoToque()) escolherDocumento({ ...acoes(), imprimir, aoFechar });
  else { imprimir(); aoFechar?.(); }
}

/** A impressão da própria tela já pronta (os relatórios autorizados de PRINT-02). */
export const imprimirPagina = () => window.print();

export const imprimirComLink = () => imprimirOuEscolher(() => ({ texto: window.location.href }));

/** Aguarda a renderização. O modo é o do momento da impressão. */
export function agendarImpressao(atraso = 300) {
  return setTimeout(() => { if (!modoToque()) window.print(); }, atraso);
}
