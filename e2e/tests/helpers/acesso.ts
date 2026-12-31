import { expect, type Page } from "@playwright/test";

const celular = (page: Page) => page.viewportSize()!.width < 768;

/** CEL-17: no celular, a ação que muda acesso, limite ou alçada pergunta antes; computador e tablet salvam direto. */
export async function confirmarNoCelular(page: Page, botao: string) {
  if (celular(page)) await page.getByRole("dialog").last().getByRole("button", { name: botao, exact: true }).click();
}

/** Aciona e confirma a pergunta, provando antes pela API que «Cancelar» não grava. `estado` lê o que a ação mudaria. */
export async function provarPergunta(page: Page, acionar: () => Promise<unknown>, botao: string, estado: () => Promise<unknown>) {
  const antes = JSON.stringify(await estado());
  await acionar();
  if (!celular(page)) return;
  await page.getByRole("dialog").last().getByRole("button", { name: "Cancelar", exact: true }).click();
  expect(JSON.stringify(await estado()), "«Cancelar» não grava").toBe(antes);
  await acionar();
  await confirmarNoCelular(page, botao);
}

export const confirmarAlteracaoDeAcesso = (page: Page) => confirmarNoCelular(page, "Alterar acesso");
