import { expect, test } from "@playwright/test";
import { cadastrarEmpresaNova } from "./helpers/empresa";

test("Versículo do dia só aparece no Início quando adicionado ao layout", async ({ page }) => {
  await page.clock.setFixedTime(new Date("2026-12-18T15:00:00Z"));
  await cadastrarEmpresaNova(page, "Painel pessoal", "versiculo");
  await page.goto("/painel"); // no celular o painel completo (CEL-03); nos demais, é o mesmo Painel do Início
  const widget = page.locator('.pn-w[data-tipo="versiculo"]');
  const editar = page.getByRole("button", { name: "Personalizar" });
  const salvar = async () => {
    await page.getByRole("button", { name: "Salvar", exact: true }).click();
    await page.getByLabel("Abrir sempre este layout ao entrar").check();
    await page.getByTestId("pn-salvar-confirmar").click();
    await expect(editar).toBeVisible();
    await page.reload();
    await expect(editar).toBeVisible();
  };
  await editar.click();
  await expect(widget).toHaveCount(0);
  await page.getByRole("button", { name: "Adicionar widget" }).click();
  const catalogo = page.locator('aside[aria-label="Adicionar widget"], [role="dialog"][aria-label="Adicionar widget"]');
  await catalogo.getByRole("searchbox", { name: "Buscar widget" }).fill("Versículo");
  await catalogo.getByRole("button", { name: "Adicionar Versículo do dia" }).click();
  await catalogo.getByRole("button", { name: "Fechar" }).last().click();
  await salvar();
  await expect(widget).toContainText(/\d+:\d+ · Paráfrase/);
  await expect(widget.locator(".pn-vazio b")).toHaveText(/\S+/);
  await editar.click();
  await widget.getByRole("button", { name: "Remover Versículo do dia" }).click();
  await salvar();
  await expect(widget).toHaveCount(0);
});
