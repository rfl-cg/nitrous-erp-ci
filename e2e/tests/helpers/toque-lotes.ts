import { expect, type Locator, type Page, type TestInfo } from "@playwright/test";
import { perfil } from "./perfil";

// Apoio dos E2E de toque (TOQUE-03): teclado que não cobre o campo e alvos de toque de 44 px. Cadastro, API, menu e vigia de erros
// vêm de `empresa.ts`, `navegacao.ts` e `erros-pagina.ts`. Usa `isMobile`/largura via `perfil`, nunca o nome do perfil.

/** Teclado aberto: a área visível encolhe; o campo focado continua inteiro dentro dela. */
export async function campoLivreComTeclado(page: Page, campo: Locator, info: TestInfo) {
  const { toque } = perfil(info);
  if (!toque) return;
  const original = page.viewportSize()!;
  const visivel = Math.round(original.height * 0.55);
  await page.setViewportSize({ width: original.width, height: visivel });
  try {
    await campo.focus();
    await campo.evaluate((el) => el.scrollIntoView({ block: "nearest" }));
    const b = (await campo.boundingBox())!;
    expect(b, "campo com caixa").not.toBeNull();
    expect(b.y, "campo abaixo do topo").toBeGreaterThanOrEqual(-1);
    expect(b.y + b.height, `campo acima do teclado (área ${visivel}px)`).toBeLessThanOrEqual(visivel + 1);
  } finally {
    await page.setViewportSize(original);
  }
}

/** Todos os alvos de toque do contêiner (botões, links, campos) com pelo menos 44 px. */
export async function alvosDe44(raiz: Locator, seletor = "button, a[href], input:not([type=hidden]):not([type=checkbox]):not([type=radio]), select, [role=button]") {
  const medidas = await raiz.locator(seletor).evaluateAll((els) =>
    els
      .filter((el) => (el as HTMLElement).checkVisibility() && !el.closest("[inert], [aria-hidden=true]"))
      .map((el) => {
        const r = el.getBoundingClientRect();
        return { n: `${el.tagName.toLowerCase()} "${(el.getAttribute("aria-label") || el.textContent || "").trim().slice(0, 30)}"`, w: r.width, h: r.height };
      })
      .filter((m) => m.w > 0 && m.h > 0 && (m.w < 43.5 || m.h < 43.5)),
  );
  expect(medidas.map((m) => `${m.n} ${Math.round(m.w)}×${Math.round(m.h)}`), "alvos de toque menores que 44 px").toEqual([]);
}
