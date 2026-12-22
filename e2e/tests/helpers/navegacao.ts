import { expect, type Locator, type Page } from "@playwright/test";

/** A gaveta do menu (o toque): o `dialog` «Menu de navegação» que `menu-gaveta` abre. Os specs que conferem a gaveta usam esta busca (TEST-84). */
export function gavetaDoMenu(page: Page): Locator {
  return page.getByRole("dialog", { name: "Menu de navegação" });
}

/** Navega pelo menu do perfil (dock no computador, gaveta no toque), sem recarregar a página. */
export async function irPara(page: Page, toque: boolean, modulo: string, sub: string) {
  if (toque) {
    await page.getByTestId("menu-gaveta").click();
    const gaveta = gavetaDoMenu(page);
    await gaveta.getByRole("button", { name: modulo, exact: true }).click();
    await gaveta.getByRole("link", { name: sub, exact: true }).click();
  } else {
    await page.getByRole("button", { name: modulo, exact: true }).hover();
    await page.getByRole("menu", { name: modulo }).getByRole("menuitem", { name: sub, exact: true }).click();
  }
}

/** Sai da conta pelo menu da conta (computador) ou pela gaveta (toque) e espera a tela de entrada. */
export async function sairDaConta(page: Page, toque: boolean) {
  if (!toque) {
    await page.getByTestId("menu-conta").click();
    await page.getByTestId("sair").click();
  } else {
    await page.getByTestId("menu-gaveta").click();
    await page.getByTestId("gaveta-sair").click();
  }
  await expect(page).toHaveURL(/\/login/);
}

/** Abre o modal «Grupo econômico» (só para quem administra a empresa) pelo menu da conta (computador) ou pela gaveta (toque): a mesma autorização e o mesmo modal. */
export async function abrirGrupoEconomico(page: Page, toque: boolean) {
  if (toque) {
    await page.getByTestId("menu-gaveta").click();
    await gavetaDoMenu(page).getByTestId("gaveta-grupo-economico").click();
  } else {
    await page.getByTestId("menu-conta").click();
    await page.getByTestId("grupo-economico-abrir").click();
  }
  await expect(page.getByTestId("grupo-economico")).toBeVisible();
}
