import { expect, type Locator, type Page } from "@playwright/test";

// Teclado virtual emulado: a janela visível (`visualViewport`) encolhe e os ouvintes reais do app (Sheet, barra de salvar) reagem.
// Era local de `mobile-formularios.spec.ts`; o toque dos lotes 27 e 28 usa o mesmo (regra 8: nada de segunda emulação).

/** Fração da altura que o teclado ocupa (45%, o padrão de `mobile-formularios`). */
export const TECLADO = 0.45;

/** Abre o teclado emulado: a janela visível passa a ter `(1 - fracao)` da altura. */
export const abrirTeclado = (page: Page, fracao = TECLADO) =>
  page.evaluate((f) => {
    const viewport = window.visualViewport!;
    Object.defineProperty(viewport, "height", { configurable: true, value: Math.round(window.innerHeight * (1 - f)) });
    viewport.dispatchEvent(new Event("resize"));
  }, fracao);

/** Fecha o teclado emulado e devolve a altura real da janela visível. */
export const fecharTeclado = (page: Page) =>
  page.evaluate(() => {
    Reflect.deleteProperty(window.visualViewport!, "height");
    window.visualViewport!.dispatchEvent(new Event("resize"));
  });

/** O campo (já com foco, SEM rolar a tela para ele) fica inteiro dentro da janela visível com o teclado aberto. */
export async function campoDentroDaJanelaVisivel(campo: Locator) {
  const medida = await campo.evaluate((el) => {
    const r = el.getBoundingClientRect();
    const vv = window.visualViewport!;
    return { topo: Math.round(r.top), base: Math.round(r.bottom), janelaTopo: Math.round(vv.offsetTop), janelaBase: Math.round(vv.offsetTop + vv.height) };
  });
  expect(medida.topo, `campo abaixo do topo da janela visível (${JSON.stringify(medida)})`).toBeGreaterThanOrEqual(medida.janelaTopo - 1);
  expect(medida.base, `campo acima do teclado (${JSON.stringify(medida)})`).toBeLessThanOrEqual(medida.janelaBase + 1);
}
