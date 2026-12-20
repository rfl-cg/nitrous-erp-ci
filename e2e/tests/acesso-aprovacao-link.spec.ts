import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { entrar } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral, TEMAS } from "./helpers/layout";

test("link simulado só decide ao confirmar", async ({ page, request }, info) => {
  const api = await empresaPorApi(request, { prefixo: "link-aprov", empresa: "Link E2E", nome: "Dono Link", base }, info);
  await entrar(page, api.email, { exato: true, titulo: "Dono" });
  const acoes: string[] = [];
  await page.route("**/v1/aprovacoes/link", async route => {
    const r = route.request();
    expect(r.method()).toBe("POST");
    acoes.push(r.postDataJSON().acao);
    await route.fulfill({ json: { tipo: "venda", alvo_numero: 21, loja_nome: "Matriz", valor: "200.00" } });
  });
  await page.goto("/a#abcdefghijklmnopqrstuv");
  const aprovar = page.getByRole("button", { name: "Aprovar", exact: true });
  await expect(aprovar).toBeVisible();
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page);
  }
  expect(acoes).toEqual(["consultar"]);
  await aprovar.click();
  await expect(page.getByText("Decisão registrada")).toBeVisible();
  expect(acoes).toEqual(["consultar", "aprovar"]);
});
