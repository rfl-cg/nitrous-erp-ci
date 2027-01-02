import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";

// natureza-56: renomear uma natureza de operação citada em regras fiscais avisa antes de salvar, leva as regras junto, e excluir a
// natureza citada é recusado dizendo onde. Roda no desktop e nos 5 perfis de toque.
test("Natureza de operação: as regras fiscais acompanham o nome novo", async ({ page }, info) => {
  const { toque, celular } = perfil(info);
  const email = emailUnico("natureza56", info);
  await cadastrarEmpresa(page, "Natureza Regras", email, { nome: "Admin Natureza" });
  const { get, post } = await apiLogada(page.request, email);
  const venda = (await get("/fiscal/naturezas?per_page=100")).items.find((n: { nome: string }) => n.nome === "Venda de mercadoria");
  await post("/fiscal/regras-ncm", { ncm: "10063021", regras: [{ grupo_tributacao: "Venda de mercadoria", cfop_interno: "5403", natureza: "Venda de mercadoria" }] });

  await page.goto("/fiscal/auxiliares?aba=naturezas");
  const linha = page.getByTestId("linha-natureza").filter({ has: page.getByText("Venda de mercadoria", { exact: true }) });
  if (celular) {
    // CEL-15B: no celular excluir fica na folha de ações da linha; tocar na linha abre a edição
    await linha.getByRole("button", { name: "Ações de Venda de mercadoria", exact: true }).click();
    await page.getByRole("button", { name: "Excluir", exact: true }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Excluir", exact: true }).click();
    await expect(page.getByText("1 regra por NCM. Remova-a dessas regras antes de excluir.")).toBeVisible();
    await linha.locator(".cel-linha-alvo").click();
  } else {
    await linha.getByRole("button", { name: "Excluir Venda de mercadoria", exact: true }).click();
    await page.getByRole("button", { name: "Excluir", exact: true }).click();
    await expect(page.getByText("1 regra por NCM. Remova-a dessas regras antes de excluir.")).toBeVisible();
    await linha.getByRole("button", { name: "Editar Venda de mercadoria", exact: true }).click();
  }
  // O aviso aparece embaixo do campo e é anunciado ao leitor de tela.
  const aviso = page.getByRole("status").filter({ hasText: /usar o novo nome/ });
  const campo = page.getByLabel("Nome da natureza");
  await expect(aviso).toHaveCount(0);
  await campo.fill("Venda de balcão nova");
  const texto = "1 regra fiscal passará a usar o novo nome (1 regra por NCM).";
  await expect(aviso).toHaveText(texto);
  await expect(campo).toHaveAccessibleDescription(texto);
  await expect(page.locator("small.hint", { hasText: texto })).toBeVisible();
  if (toque) await verificaLayout(page, { minimo: 44, navegacao: ".top, .gv" });
  await page.getByTestId("salvar-natureza").click();
  await expect(page.getByTestId("linha-natureza").filter({ hasText: "Venda de balcão nova" })).toBeVisible();
  const regras = await get("/fiscal/regras-ncm");
  expect(regras.items[0].regras[0].natureza).toBe("Venda de balcão nova");
  expect((await get(`/fiscal/naturezas/${venda.id}`)).em_regras).toBe(1);
});
