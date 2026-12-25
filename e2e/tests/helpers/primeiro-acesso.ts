import { expect, type Page } from "@playwright/test";

/**
 * Empresa nova abre a configuração («Configurar o Nitrous», tela «Olá») logo depois do código do e-mail. Os specs que não a testam,
 * logo depois de "Criar conta", escolhem «Pular tudo e ir para o Início» e seguem para o Início como antes. Os que já estão no
 * Início passam direto.
 */
export async function fazerDepois(page: Page) {
  const pularTudo = page.getByTestId("cfg-pular-tudo");
  const inicio = page.getByRole("heading", { level: 1, name: /^(Bom dia|Boa tarde|Boa noite), \S/ });
  await expect(pularTudo.or(inicio)).toBeVisible({ timeout: 30_000 });
  if (await pularTudo.isVisible()) {
    await pularTudo.click();
    await expect(inicio).toBeVisible();
  }
}
