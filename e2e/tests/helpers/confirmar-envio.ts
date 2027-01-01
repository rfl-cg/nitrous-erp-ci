import { expect, type Page } from "@playwright/test";

/**
 * A pergunta que o celular faz antes de enviar qualquer coisa à Sefin ou à SEFAZ: confere o ambiente informado e confirma.
 * Os E2E rodam sempre em homologação. O botão espera o toque assentar (`aria-disabled`), e o clique do Playwright aguarda.
 */
export async function confirmarEnvio(page: Page, titulo: string | RegExp, botao: string) {
  const pergunta = page.getByRole("dialog", { name: titulo, exact: typeof titulo === "string" });
  await expect(pergunta).toContainText("Ambiente: Homologação");
  await pergunta.getByRole("button", { name: botao, exact: true }).click();
  await expect(pergunta).toBeHidden();
}
