import { expect, type Page } from "@playwright/test";
import { arrastar } from "./toque";

// VC-07: o quadro de assinatura do Modo vendedor nos testes (saiu de `mobile-campo-assinatura.spec.ts` para os dois specs usarem).

/** Desenha um traço dentro do quadro: toque de verdade (CDP) nos perfis de toque, mouse no computador. */
export async function desenharAssinatura(page: Page, toque: boolean) {
  const quadro = page.getByTestId("assinatura-canvas");
  await expect(quadro).toBeVisible();
  // a gaveta ainda desliza (sheet-in, 180 ms) quando o quadro aparece: sem esperar a posição assentar, em máquina carregada o traço cai fora do quadro e «Confirmar» nunca habilita
  // sem depender de duas leituras seguidas parecerem iguais (com a máquina carregada o quadro pode não ter avançado entre elas):
  // espera as animações finitas da página terminarem e dois quadros de pintura
  await page.evaluate(async () => {
    await Promise.all(document.getAnimations().filter((a) => a.effect?.getTiming().iterations !== Infinity).map((a) => a.finished.catch(() => undefined)));
    await new Promise<void>((ok) => requestAnimationFrame(() => requestAnimationFrame(() => ok())));
  });
  // a folha rola (a foto da fachada fica abaixo do quadro): com o quadro fora da vista o traço cairia fora dele
  await quadro.scrollIntoViewIfNeeded();
  let b = (await quadro.boundingBox())!;
  await expect
    .poll(async () => {
      const antes = b;
      b = (await quadro.boundingBox())!;
      return b.x === antes.x && b.y === antes.y && b.width === antes.width && b.height === antes.height;
    })
    .toBe(true);
  const pts = Array.from({ length: 24 }, (_, i) => ({ x: b.x + b.width * (0.1 + 0.035 * i), y: b.y + b.height * (0.5 + 0.28 * Math.sin(i / 2.2)) }));
  if (toque) {
    await arrastar(page, pts[0]!, pts.slice(1));
  } else {
    await page.mouse.move(pts[0]!.x, pts[0]!.y);
    await page.mouse.down();
    for (const p of pts.slice(1)) await page.mouse.move(p.x, p.y, { steps: 2 });
    await page.mouse.up();
  }
}

/** O aparelho que ainda vai perguntar da localização mostra a tela de explicação; quem já negou vai direto ao quadro. */
export async function abrirQuadroSemLocalizacao(page: Page) {
  const quadro = page.getByTestId("assinatura-quadro");
  const sem = page.getByTestId("assinatura-sem-localizacao");
  await expect(quadro.or(sem)).toBeVisible();
  if (await sem.isVisible()) await sem.click();
  await expect(quadro).toBeVisible();
}

/** VU-04: depois de confirmar a assinatura abre a folha «Pedido assinado»; «Deixar guardado» volta à lista, onde o pedido está. */
export async function deixarGuardado(page: Page) {
  await page.getByTestId("campo-assinado-guardar").click();
  await expect(page.getByTestId("campo-assinado-folha")).toHaveCount(0);
}
