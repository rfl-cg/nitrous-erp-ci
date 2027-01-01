import { expect, type Page } from "@playwright/test";

// No celular (CEL-16A) as ações do relatório mudaram de lugar: colunas e impressão ficam em «Mais ações», o período na folha
// de filtros e, no montador, campos, filtros e agrupamento em folhas. No computador e no tablet estas funções não mudam o fluxo.
export const noCelular = (page: Page) => (page.viewportSize()?.width ?? 1920) < 768;

export async function abrirColunas(page: Page) {
  if (noCelular(page)) await page.getByTestId("rel-mais").click();
  await page.getByTestId("rel-colunas").click();
}

/** O botão «Imprimir» à vista (no rodapé ou, no celular, em «Mais ações»). */
export async function botaoImprimir(page: Page) {
  const botao = page.getByTestId("rel-imprimir").first();
  const mais = page.getByTestId("rel-mais");
  await expect(botao.or(mais).first()).toBeVisible({ timeout: 30_000 });
  if (!(await botao.isVisible())) await mais.click();
  return botao;
}

export async function filtrarPeriodo(page: Page, atalho: string) {
  if (!noCelular(page)) {
    await page.getByTestId("rel-periodo").click();
    await page.getByRole("button", { name: atalho, exact: true }).click();
    return;
  }
  await page.getByTestId("rel-busca").click();
  await page.getByTestId("rel-busca-painel").getByRole("button", { name: atalho, exact: true }).click();
  await page.getByTestId("rel-gerar").click();
}

/** Montador de relatório personalizado: no celular abre a folha da parte pedida (fechando a que estiver aberta). */
export async function parteDoMontador(page: Page, parte: "campos" | "filtros" | "agrupar" | "resultado") {
  if (!noCelular(page)) return;
  const folha = page.locator(".cel-folha");
  if (await folha.isVisible()) {
    await page.keyboard.press("Escape");
    await expect(folha).toBeHidden();
  }
  if (parte !== "resultado") await page.getByTestId(`pers-abrir-${parte}`).click();
}

/** Fecha a busca avançada: no computador o próprio botão fecha; no celular ela é uma folha por cima dele, fechada pelo Esc. */
export async function fecharBusca(page: Page) {
  if (!noCelular(page)) return page.getByTestId("rel-busca").click();
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("rel-busca-painel")).toBeHidden();
}
