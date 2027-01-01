import { expect, type Page } from "@playwright/test";
import { abrirContaNoToque, botaoDoMenu, ehCelular } from "./navegacao";

// Os gestos da troca de loja, iguais no computador e no toque (TROCA-LOJA-62/63).

/** A grade de lojas aberta: a faixa do topo (computador, tablet) ou a folha «Trocar de loja» (celular). */
export const faixaDeLojas = (page: Page) => page.locator(".pop.faixa.open").or(page.getByRole("dialog", { name: "Trocar de loja" }));

/** Abre o seletor de loja: o do topo (computador, tablet e celular numa tarefa); no resto do celular, a linha «Loja» da conta. */
export async function abrirSeletorDeLoja(page: Page) {
  // `:visible`: ao deitar o celular, o alto anterior fica escondido no documento até a gaveta do tablet carregar
  const doTopo = page.locator('button[data-testid="loja-atual"]:visible');
  if (!(await ehCelular(page))) return doTopo.click();
  const visivel = page.locator('button[data-testid="loja-atual"]:visible, .fin-cel-form .cel-topo-sub:visible');
  await expect(visivel.or(botaoDoMenu(page)).first()).toBeVisible();
  if (await visivel.count()) return visivel.first().click();
  await abrirContaNoToque(page);
  await page.getByTestId("conta-loja").click();
}

/** Pede a loja pelo seletor (no toque ele abre uma folha). */
export async function pedirNoTopo(page: Page, nome: string) {
  await abrirSeletorDeLoja(page);
  // `.sheet-overlay`: a folha que acabou de fechar deixa uma cópia inerte durante a animação de saída
  await page.locator(".pop.open button, .sheet-overlay button").filter({ hasText: nome }).click();
}

/** A troca terminou: o topo já mostra a loja (quando informada), a cortina saiu e o conteúdo novo está à vista. */
export async function cortinaSaiu(page: Page, loja?: string) {
  if (loja) await expect(page.getByTestId("loja-atual").locator(".n")).toContainText(loja, { timeout: 15_000 });
  await expect(page.getByTestId("cortina-troca")).toHaveCount(0, { timeout: 8000 });
  await expect(page.locator("html")).not.toHaveAttribute("data-carregando", /./, { timeout: 15_000 });
}
