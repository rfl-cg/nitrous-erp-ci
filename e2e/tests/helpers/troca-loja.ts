import { expect, type Page } from "@playwright/test";

// Os gestos da troca de loja, iguais no computador e no toque (TROCA-LOJA-62/63).

/** Pede a loja pelo seletor do topo (no toque ele abre uma folha). */
export async function pedirNoTopo(page: Page, nome: string) {
  await page.getByTestId("loja-atual").click();
  // `.sheet-overlay`: a folha que acabou de fechar deixa uma cópia inerte durante a animação de saída
  await page.locator(".pop.open button, .sheet-overlay button").filter({ hasText: nome }).click();
}

/** A cortina saiu e o conteúdo da loja nova está à vista. */
export async function cortinaSaiu(page: Page) {
  await expect(page.getByTestId("cortina-troca")).toHaveCount(0, { timeout: 8000 });
  await expect(page.locator("html")).not.toHaveAttribute("data-carregando", /./, { timeout: 15_000 });
}
