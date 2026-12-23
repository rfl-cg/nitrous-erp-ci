import { expect, type Page } from "@playwright/test";

/**
 * Empresa nova abre a configuração («Configurar o Nitrous», ONB-01: tela «Olá») logo depois do código do e-mail; o passo a
 * passo antigo (E-04) só abre em /primeiro-acesso?etapa=. Os specs que não os testam, logo depois de "Criar conta", escolhem
 * «Pular tudo e ir para o Início» (ou "Fazer depois", no antigo) e seguem para o Início como antes. Os que já estão no Início passam direto.
 */
export async function fazerDepois(page: Page) {
  const depois = page.getByTestId("pa-depois");
  const pularTudo = page.getByTestId("cfg-pular-tudo");
  const inicio = page.getByRole("heading", { level: 1, name: /^(Bom dia|Boa tarde|Boa noite), \S/ });
  await expect(depois.or(pularTudo).or(inicio)).toBeVisible({ timeout: 30_000 });
  if (await pularTudo.isVisible()) {
    await pularTudo.click();
    await expect(inicio).toBeVisible();
  } else if (await depois.isVisible()) {
    await depois.click();
    await expect(inicio).toBeVisible();
  }
}
