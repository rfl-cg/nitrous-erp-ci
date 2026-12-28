import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { emailUnico, cadastrarEmpresa } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// ROB-25: a lista de rotas do dia corta em 500; quando a API manda X-Lista-Truncada: <teto> a tela avisa «Mostrando só as <teto> primeiras
// (há mais registros)»; sem o cabeçalho o aviso não existe. A resposta é interceptada (semear 501 rotas não cabe num E2E).

test("rotas do dia: aviso de lista cortada só com o cabeçalho", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  await cadastrarEmpresa(page, "Lista Truncada E2E", emailUnico("lista.truncada", info), { nome: "Admin Truncada" });

  let truncada = false;
  await page.route(/\/v1\/rotas-visita\?/, async (route) => {
    if (route.request().method() !== "GET") return route.fallback();
    await route.fulfill({ status: 200, contentType: "application/json", headers: truncada ? { "X-Lista-Truncada": "500", "Access-Control-Expose-Headers": "X-Lista-Truncada" } : {}, body: "[]" });
  });

  await page.goto("/vendas/rotas-visita");
  await expect(page.getByTestId("rotas-hoje")).toBeVisible();
  await expect(page.getByTestId("lista-truncada")).toHaveCount(0);

  truncada = true;
  await page.reload();
  await expect(page.getByTestId("rotas-hoje")).toBeVisible();
  await expect(page.getByTestId("lista-truncada")).toBeVisible();
  await expect(page.getByTestId("lista-truncada")).toContainText("Exibindo apenas as 500 primeiras (há mais registros).");
  await semRolagemLateral(page);
});
