import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { aplicarTema } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

test("fotos", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const b = "Zona " + "Atacado e Varejo de Materiais de Construção e Acabamento da Região Metropolitana do Vale ".repeat(2).slice(0, 115).trimEnd().padEnd(115, "s");
  const api = await empresaPorApi(request, { prefixo: "trocafotos", empresa: "Matriz Fotos", nome: "Admin Troca" }, info);
  await api.post("/lojas", { nome: b });
  const cliente = await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Preso" });
  await entrar(page, api.email, { aguardarSaida: true });
  const larguras = info.project.use.hasTouch ? [null] : [1920, 1366];
  for (const largura of larguras) for (const tema of ["light", "dark"]) { // roteiro:larguras:ok foto temporária
    if (largura) await page.setViewportSize({ width: largura, height: 900 });
    await page.unrouteAll({ behavior: "ignoreErrors" });
    await page.goto(`/cadastros/clientes/${cliente.id}/editar`);
    await expect(page.getByLabel("Nome completo")).toHaveValue("Cliente Preso");
    await aplicarTema(page, tema);
    await page.route(`**/v1/clientes/${cliente.id}`, () => undefined);
    const atual = await page.getByTestId("loja-atual").locator(".n").innerText();
    await page.getByTestId("loja-atual").click();
    await page.locator(".pop.open button, .sheet-overlay button").filter({ hasText: atual.startsWith("Zona") ? "Matriz Fotos" : "Zona" }).click();
    const nome = `${info.project.name}-${largura ?? page.viewportSize()!.width}-${tema}`;
    await expect(page.getByTestId("cortina-troca")).toBeVisible();
    await expect.poll(async () => Math.round((await page.getByTestId("cortina-troca").boundingBox())?.x ?? -1)).toBe(0);
    await page.getByTestId("cortina-troca").locator("b").evaluate((e) => Promise.all(e.getAnimations().map((x) => x.finished)));
    await info.attach(`${nome}-1-cortina`, { body: await page.screenshot(), contentType: "image/png" });
    await expect(page.getByTestId("cortina-troca")).toHaveCount(0, { timeout: 8000 });
    await info.attach(`${nome}-2-carregando`, { body: await page.screenshot(), contentType: "image/png" });
    await expect(page.getByTestId("troca-espera").getByRole("button", { name: "Recarregar" })).toBeVisible({ timeout: 20_000 });
    await info.attach(`${nome}-3-demorou`, { body: await page.screenshot(), contentType: "image/png" });
  }
  expect("falha de propósito: só para o espelho guardar as fotos").toBe("");
});
