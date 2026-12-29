// Sem imports de propósito: documentos.ts e format.ts dependem um do outro, e este arquivo fica fora do ciclo.
// format.ts o reexporta (`abrirNovaAba`), e é de lá que as telas o importam.
/**
 * DUP-162: abre `url` numa aba nova e devolve a janela (ou `null` se o navegador bloqueou).
 * `noopener` na lista de recursos faz window.open devolver sempre null (mesmo com a aba aberta), o que
 * acionaria `seBloqueada` com a aba já aberta. Por isso abre sem ele e corta o opener na hora
 * (equivale ao noopener, como em fiscal/nfse/comum.tsx); só `semNoopener` mantém o opener.
 * `seBloqueada`: o que fazer quando o navegador não deixa abrir (recebe a URL). Padrão: abrir na mesma
 * aba (`location.assign`), para o clique nunca morrer em silêncio. Quem não quer isso passa a sua função.
 *
 * Quando usar cada um (DUP-169): o padrão (`location.assign`) só serve se sair da tela é o que a pessoa quer
 * (ex.: o encarte, que vai para a URL de propósito). Quando a tela tem estado que se perde (pedido em edição,
 * filtro, rascunho), passe `avisoPopupBloqueado(toast)`: avisa e fica na tela. Quem baixa o arquivo no lugar
 * (Etiquetas) passa a própria função.
 */
export function abrirNovaAba(
  url: string,
  opcoes: { semNoopener?: boolean; seBloqueada?: (url: string) => void } = {},
): Window | null {
  const w = window.open(url, "_blank");
  if (w) {
    if (!opcoes.semNoopener) w.opener = null;
  } else (opcoes.seBloqueada ?? ((u: string) => window.location.assign(u)))(url);
  return w;
}

/** Texto do aviso quando o navegador bloqueia a janela nova (um só, para todas as telas). */
export const MSG_POPUP_BLOQUEADO = "O navegador bloqueou a janela. Libere os pop-ups deste site e tente novamente.";

/** Aviso mínimo que `useToast()` satisfaz; fica aqui para este arquivo continuar sem imports. */
export type AvisoToast = (msg: string, tipo?: "ok" | "erro") => void;

/** `seBloqueada` que avisa e fica na tela: `abrirNovaAba(url, { seBloqueada: avisoPopupBloqueado(toast) })`. */
export const avisoPopupBloqueado = (toast: AvisoToast) => (): void => toast(MSG_POPUP_BLOQUEADO, "erro");
