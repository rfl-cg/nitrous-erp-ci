import { expect, test } from "@playwright/test";
import { perfil } from "./helpers/perfil";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { emTodasAsLarguras } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

test("Central: busca, atalhos, permissões e layout", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const u = info.project.use;
  const ctx = await contextoDoPerfil(browser, info);
  const page = await ctx.newPage();
  try {
    await cadastrarEmpresa(page, "Central de configurações", emailUnico("central", info), { nome: "Admin Central" });
    await page.goto("/configuracoes");
    const busca = page.getByRole("searchbox", { name: "Buscar configuração" });
    await busca.fill("certificado");
    await page.getByRole("link", { name: /Certificado digital/ }).click();
    await expect(page).toHaveURL(/aba=certificado/);
    // CEL-15B: no celular a aba tem o próprio título
    await expect(page.getByRole("heading", { name: perfil(info).celular ? "Certificado digital A1" : "Selecione o certificado digital da empresa" })).toBeVisible();
    await page.goto("/configuracoes");
    await busca.fill("CSC");
    await page.getByRole("link", { name: /Fiscal: NF-e/ }).click();
    await expect(page).toHaveURL(/aba=configuracoes/);
    await page.goto("/configuracoes");
    await busca.fill("usuario");
    await expect(page.getByRole("link", { name: /Usuários/ })).toBeVisible();
    await busca.fill("senha");
    await expect(page.getByRole("link", { name: /Certificado digital/ })).toBeVisible();
    // A CF-07 registrou a rota da logomarca: o destino que a CF-01 escondia agora aparece.
    await busca.fill("logo");
    await expect(page.getByRole("link", { name: /Logomarca/ })).toHaveAttribute("href", "/configuracoes/marca");
    await busca.fill("xyzinexistente");
    await expect(page.getByText("Nenhuma configuração encontrada")).toBeVisible();
    await busca.fill("");
    await emTodasAsLarguras(page, async ({ width }) => {
      const caixa = await page.locator(".config-central").boundingBox();
      expect(caixa!.x + caixa!.width).toBeLessThanOrEqual(width + 1);
      // CEL-17A: no celular o índice é por grupos curtos; a opção aparece dentro do grupo (desenho `config`)
      await expect(page.getByRole("link", { name: width < 768 ? /Usuários e acessos/ : /Grupos de acesso/ })).toBeVisible();
    }, { larguras: perfil(info).larguras });
    // Limita a resposta de sessão para conferir que o índice nunca revela itens sem permissão.
    await page.route("**/v1/auth/me", async (route) => {
      const res = await route.fetch();
      const me = await res.json();
      await route.fulfill({ response: res, json: { ...me, permissoes: [] } });
    });
    await page.reload();
    if (page.viewportSize()!.width < 768) await page.getByRole("link", { name: /^Conexões/ }).click();
    await expect(page.getByRole("link", { name: /Aplicativos conectados/ })).toBeVisible();
    await expect(page.locator(".config-central").getByRole("link", { name: /Grupos de acesso|Certificado digital|Chaves de API/ })).toHaveCount(0);
    await busca.fill("certificado");
    await expect(page.getByText("Nenhuma configuração encontrada")).toBeVisible();
  } finally { await ctx.close(); }
});
