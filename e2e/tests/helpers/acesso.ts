import type { Page } from "@playwright/test";

/** CEL-17A: no celular, mudar o acesso de um grupo com pessoas pergunta antes; computador e tablet salvam direto. */
export async function confirmarAlteracaoDeAcesso(page: Page) {
  if (page.viewportSize()!.width < 768) await page.getByRole("button", { name: "Alterar acesso" }).click();
}
