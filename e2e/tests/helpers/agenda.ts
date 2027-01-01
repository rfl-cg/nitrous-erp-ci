import type { Page } from "@playwright/test";

/**
 * Ação do alto da Agenda (assinar, Google, Outlook). No celular (CEL-18) ela mora em «Mais ações»: abre a folha antes e devolve o
 * mesmo `data-testid`. No computador e no tablet o botão já está à vista.
 */
export async function acaoDaAgenda(page: Page, testid: string) {
  if ((page.viewportSize()?.width ?? 1280) < 768) await page.getByTestId("agenda-mais").click();
  return page.getByTestId(testid);
}

/** «Novo item»: no celular (CEL-18) é o botão do meio da barra; no computador e no tablet, o botão do alto da Agenda. */
export async function novoNaAgenda(page: Page) {
  if ((page.viewportSize()?.width ?? 1280) < 768) await page.locator(".cel-barra").getByRole("link", { name: "Novo item" }).click();
  else await page.getByTestId("agenda-novo").click();
}
