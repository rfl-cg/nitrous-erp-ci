import { expect, test } from "@playwright/test";

// S-02 — NITROUS_CADASTRO_ABERTO: a tela de login só oferece "Criar conta" quando o servidor aceita empresa nova.
// O servidor de verdade segue aberto (os outros testes cadastram empresas); a resposta de /auth/opcoes é simulada.

const opcoes = (aberto: boolean) => (page: import("@playwright/test").Page) =>
  page.route("**/v1/auth/opcoes", (r) => r.fulfill({ json: { cadastro_aberto: aberto } }));

test("cadastro aberto: o login oferece o link e o formulário aparece", async ({ page }) => {
  await opcoes(true)(page);
  await page.goto("/login");
  await expect(page.getByRole("link", { name: "Cadastre sua empresa" })).toBeVisible();
  await page.getByRole("link", { name: "Cadastre sua empresa" }).click();
  await expect(page.getByLabel("Nome da empresa")).toBeVisible();
});

test("cadastro fechado: o login esconde o link e /cadastro avisa", async ({ page }) => {
  await opcoes(false)(page);
  await page.goto("/login");
  await expect(page.getByRole("button", { name: "Entrar" })).toBeVisible();
  await expect(page.getByRole("link", { name: "Cadastre sua empresa" })).toHaveCount(0);
  await page.goto("/cadastro");
  await expect(page.getByTestId("cadastro-fechado")).toBeVisible();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Cadastro fechado");
  await expect(page.getByLabel("Nome da empresa")).toHaveCount(0);
});
