// DUP-52: consultas de mídia do navegador num lugar só. Antes, «a pessoa pediu menos movimento?» estava escrita à mão
// em 11 arquivos, os ganchos de `matchMedia` em 3 e a vibração em 3. Quem precisa disso importa daqui; a guarda
// scripts/check-midia.mjs reprova `matchMedia(` e `navigator.vibrate` fora deste arquivo (exceção: shell/modo-ui.ts).
// Sem `matchMedia` (SSR, teste sem janela) tudo responde «não casa»; a checagem fica aqui dentro.
import { useMemo, useSyncExternalStore } from "react";

const REDUZ_MOVIMENTO = "(prefers-reduced-motion: reduce)";

const lista = (consulta: string): MediaQueryList | null => (typeof matchMedia === "function" ? matchMedia(consulta) : null);

/** Lê a consulta agora (`true` se casa). Sem `matchMedia`, `false`. */
export const casa = (consulta: string): boolean => lista(consulta)?.matches ?? false;

/** A pessoa pediu menos movimento? Lê na hora de cada chamada (quem quer o valor de uma vez só guarda o resultado). */
export const reduzMovimento = (): boolean => casa(REDUZ_MOVIMENTO);

/** Computador com mouse ou touchpad: passa por cima e aponta fino. */
export const CONSULTA_MOUSE = "(hover: hover) and (pointer: fine)";

/** Mouse ou trackpad como ponteiro principal (`(pointer: fine)`). */
export const ponteiroFino = (): boolean => casa("(pointer: fine)");

/** Dedo como ponteiro principal (`(pointer: coarse)`). */
export const ponteiroGrosso = (): boolean => casa("(pointer: coarse)");

/** Assinatura do evento `change` da consulta (no formato de `useSyncExternalStore`); sem `matchMedia` não faz nada. */
export const assinarMedia = (consulta: string) => (aviso: () => void) => {
  const m = lista(consulta);
  m?.addEventListener("change", aviso);
  return () => m?.removeEventListener("change", aviso);
};

/** Gancho reativo: valor atual da consulta (já certo no primeiro render, sem piscar) e atualiza no evento `change`. */
export function useMedia(consulta: string): boolean {
  const assinar = useMemo(() => assinarMedia(consulta), [consulta]);
  return useSyncExternalStore(assinar, () => casa(consulta), () => false);
}

export type TipoVibracao = "ok" | "erro" | "toque" | "envio";

/**
 * Vibra o aparelho, quando ele sabe vibrar. `ok` e `erro` são o retorno do leitor e da contagem e ficam mudos com
 * menos movimento pedido; `toque` é a confirmação curta do segurar (grade de horários), que sempre vibrou. `envio` é o pedido
 * que chegou ao sistema (CEL-05): três toques curtos, também mudos com menos movimento.
 */
export function vibrar(tipo: TipoVibracao): void {
  if (typeof navigator === "undefined" || !navigator.vibrate) return;
  if (tipo === "toque") navigator.vibrate(8);
  else if (!reduzMovimento()) navigator.vibrate(tipo === "ok" ? 40 : tipo === "envio" ? [35, 60, 45] : [60, 50, 60]);
}
