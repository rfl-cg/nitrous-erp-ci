import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa } from "./helpers/empresa";
import { semRolagemLateral } from "./helpers/layout";
import { configFiscal } from "./helpers/nfse";
import { emailUnico } from "./helpers/unico";

// sped-58: o estoque escriturado (bloco K) na EFD nasce desligado e o administrador liga em Fiscal › Configurações. O arquivo é
// coberto pelos testes Go. Roda no computador e nos perfis de toque.

const CHAVE = "Informar o estoque (bloco K) na EFD";

test("fiscal: o administrador liga o estoque (bloco K) na EFD, que nasce desligado", async ({ page }, info) => {
  const email = emailUnico("efd.blocok", info);
  await cadastrarEmpresa(page, "Atacado Bloco K E2E", email);
  const api = await apiLogada(page.request, email);
  await api.put("/fiscal/config", configFiscal("Atacado Bloco K Ltda", "Atacado Bloco K"));
  expect((await api.get("/fiscal/config")).efd_bloco_k).toBeFalsy();

  await page.goto("/fiscal/auxiliares");
  await page.getByRole("tab", { name: "Configurações" }).click();
  const chave = page.getByRole("switch", { name: CHAVE });
  await expect(page.getByText("obrigatório para atacadistas")).toBeVisible();
  await expect(chave).toHaveAttribute("aria-checked", "false");
  await chave.click();
  await expect(chave).toHaveAttribute("aria-checked", "true");
  await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
  await page.getByTestId("salvar-config-fiscal").click();
  await expect(page.getByText("Configurações fiscais salvas")).toBeVisible();
  expect((await api.get("/fiscal/config")).efd_bloco_k).toBe(true);
});
