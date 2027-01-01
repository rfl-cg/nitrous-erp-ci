import { expect, test } from "@playwright/test";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// CEL-17A: o índice de Configurações em grupos no celular, o «voltar» de cada seção e as áreas de permissão uma por vez.
test("Configurações no celular: grupos, voltar e uma área de permissão por vez", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const ctx = await contextoDoPerfil(browser, info);
  const page = await ctx.newPage();
  try {
    await cadastrarEmpresa(page, "Configurações no celular", emailUnico("cfg-cel", info), { nome: "Admin Celular" });
    await page.goto("/configuracoes");
    const celular = page.viewportSize()!.width < 768;
    if (!celular) {
      await expect(page.getByRole("link", { name: /Grupos de acesso/ })).toBeVisible();
      return;
    }
    await page.getByRole("link", { name: /Usuários e acessos/ }).click();
    await expect(page.getByRole("heading", { level: 1, name: "Usuários e acessos" })).toBeVisible();
    await expect(page.getByRole("link", { name: /Delegação de acesso/ })).toBeVisible();
    await page.getByRole("link", { name: /Grupos de acesso/ }).click();
    await expect(page.getByRole("heading", { level: 1, name: "Grupos de acesso" })).toBeVisible();

    await page.getByRole("button", { name: "Novo grupo" }).click();
    const janela = page.getByRole("dialog");
    await janela.getByLabel("Nome", { exact: true }).fill("Caixa do celular");
    const areas = janela.locator(".cfg-cel-area");
    await areas.nth(0).locator("summary").click();
    await expect(areas.nth(0)).toHaveAttribute("open", "");
    await areas.nth(1).locator("summary").click();
    await expect(areas.nth(1)).toHaveAttribute("open", "");
    await expect(areas.nth(0)).not.toHaveAttribute("open", "");
    // grupo novo não tem pessoas: salva sem pergunta
    await janela.getByRole("button", { name: "Salvar grupo" }).click();
    await expect(page.getByText("Grupo salvo.")).toBeVisible();

    await page.getByRole("button", { name: "Voltar" }).click();
    await expect(page.getByRole("heading", { level: 1, name: "Usuários e acessos" })).toBeVisible();
  } finally {
    await ctx.close();
  }
});
