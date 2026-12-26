// TEMPORÁRIO (não vai para o branch): fotos da faixa e da gaveta a 125% no celular; reprova de propósito para o GitHub guardar o relatório.
import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { assentar, semEsqueleto } from "./helpers/esperas";
import { aplicarTema } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

test("fotos a 125%", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const api = await empresaPorApi(request, { prefixo: "fotos", empresa: "Alfa Comércio", nome: "Admin Fotos" }, info);
  await api.post("/lojas", { nome: "Hipermercado".repeat(6).slice(0, 61) });
  for (let i = 3; i <= 7; i++) await api.post("/lojas", { nome: `Delta ${i}` });
  await entrar(page, api.email, { aguardarSaida: true });
  await api.chamar("PUT", "/eu/preferencias/tamanho_tela", { percentual: 125 });
  const foto = async (nome: string) => {
    await assentar(page);
    await info.attach(`${info.project.name}-${nome}`, { body: await page.screenshot(), contentType: "image/png" });
  };
  for (const tema of ["light", "dark"]) { // roteiro:larguras:ok foto temporária
    await page.goto("/");
    await page.reload();
    await expect(page.getByTestId("loja-atual")).toBeVisible();
    await semEsqueleto(page);
    await aplicarTema(page, tema);
    await page.getByTestId("loja-atual").click();
    await expect(page.locator(".pop.faixa.open .lj-tile")).toHaveCount(7);
    await foto(`${tema}-faixa`);
    await page.keyboard.press("Escape");
    await page.goto("/configuracoes/lojas");
    await expect(page.getByTestId("loja-atual")).toBeVisible();
    await semEsqueleto(page);
    await aplicarTema(page, tema);
    await page.getByTestId("menu-gaveta").click();
    await page.locator('[aria-controls="gv-lojas"]').click();
    await expect(page.locator("#gv-lojas .lj-tile")).toHaveCount(7);
    await page.locator("#gv-lojas").scrollIntoViewIfNeeded();
    await foto(`${tema}-gaveta`);
    await page.keyboard.press("Escape");
  }
  await api.chamar("PUT", "/eu/preferencias/tamanho_tela", { percentual: 100 });
  expect(false, "de propósito: só para o relatório com as fotos subir").toBe(true);
});
