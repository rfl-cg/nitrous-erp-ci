import type { Page } from "@playwright/test";
import { aplicarTema } from "./layout";

// Fotos para conferência visual (o espelho sempre guarda e2e/test-results/telas) e texto ampliado.
const LARGURAS: Record<string, { width: number; height: number } | undefined> = { desktop: { width: 1366, height: 900 }, celular: { width: 390, height: 844 } };

/** Fotografa claro e escuro em 1366 px (rodada de computador) e 390 px (rodada de celular); nas demais não faz nada. */
export async function fotografar(page: Page, projeto: string, nome: string, inteira = true) {
  const tamanho = LARGURAS[projeto];
  if (!tamanho) return;
  const antes = page.viewportSize();
  await page.setViewportSize(tamanho);
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    // a foto espera a gaveta entrar e a troca de cores terminar
    await page.evaluate(() => Promise.all(document.getAnimations().filter((x) => x.effect?.getTiming().iterations !== Infinity).map((x) => x.finished.catch(() => null))));
    await page.screenshot({ path: `test-results/telas/${nome}-${projeto}-${tema}.png`, fullPage: inteira });
  }
  await aplicarTema(page, "light");
  if (antes) await page.setViewportSize(antes);
}

/** Texto a 200%: o tamanho calculado de cada elemento, dobrado. */
export const dobrarTexto = (page: Page) =>
  page.evaluate(() => {
    const medidas = [...document.querySelectorAll<HTMLElement>("body *")].map((el) => [el, parseFloat(getComputedStyle(el).fontSize)] as const);
    for (const [el, px] of medidas) el.style.fontSize = `${px * 2}px`;
  });
