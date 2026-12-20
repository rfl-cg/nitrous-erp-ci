import { expect, test } from "@playwright/test";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";

test("Perfil de IA e uso sem chamadas ao modelo", async ({ page }, info) => {
  await cadastrarEmpresa(page, "Perfil de IA", emailUnico("perfil.ia", info), { nome: "Admin IA" });
  await page.goto("/configuracoes/grupos");
  await page.getByRole("tab", { name: "IA", exact: true }).click();
  const painel = page.getByRole("region", { name: "Perfil de IA" });
  await expect(painel.getByText("Uso de IA", { exact: true })).toBeVisible();
  await expect(painel.getByText(/Total do mês/)).toBeVisible();
  await expect(painel.getByText(/Salvar um rascunho/)).toBeVisible();
  expect(await painel.evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
});
