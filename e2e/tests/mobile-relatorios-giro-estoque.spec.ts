import { expect, test } from "@playwright/test";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { semRolagemLateral } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

test("LX-14c oferece o widget «Capital parado» no Painel (catálogo e permissão de custos)", async ({ browser }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const page = await browser.newPage();
  try {
    await cadastrarEmpresa(page, "Painel Capital Parado", emailUnico("lx14cw", test.info()), { nome: "Admin LX14w" });
    await page.goto("/painel");
    await page.getByRole("button", { name: "Personalizar" }).click();
    await page.getByRole("button", { name: "Adicionar widget" }).click();
    await page.getByRole("searchbox", { name: "Buscar widget" }).fill("capital parado");
    const adicionar = page.getByRole("button", { name: "Adicionar Capital parado" });
    await expect(adicionar).toBeEnabled(); // o administrador tem relatorios.custos.ver
    await adicionar.click();
    const w = page.locator('.pn-w[data-tipo="kpi_capital_parado"]');
    await expect(w).toBeVisible();
    await expect(w.locator(".pn-kpi-v")).toBeVisible();
    await semRolagemLateral(page, { repetir: true });
  } finally {
    await page.close();
  }
});

test("LX-14c abre o relatório «Giro do estoque» ao lado do «Estoque parado», sem rolagem lateral", async ({ browser }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const page = await browser.newPage();
  try {
    await cadastrarEmpresa(page, "Giro do Estoque", emailUnico("lx14cr", test.info()), { nome: "Admin LX14r" });
    await page.goto("/relatorios/estoque/giro-estoque");
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Giro do estoque");
    await semRolagemLateral(page, { repetir: true });
    await page.goto("/relatorios/estoque/estoque-parado"); // o relatório do EST-07 segue no lugar
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Estoque parado");
  } finally {
    await page.close();
  }
});
