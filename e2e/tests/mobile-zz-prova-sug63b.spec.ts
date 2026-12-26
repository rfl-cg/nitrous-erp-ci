import { test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// PROVA DE REVISÃO (não vai para o origin).
const nota = (...p: unknown[]) => console.log("PROVA", ...p);
const pausa = (page: import("@playwright/test").Page, ms: number) => page.evaluate((m) => new Promise((r) => setTimeout(r, m)), ms);

test("prova: Tab no campo de cliente vazio com escolhidos recentemente", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const c = await empresaPorApi(request, { prefixo: "prova.tab", empresa: "Loja da Prova", nome: "Revisora" }, info);
  await c.post("/clientes", { tipo_pessoa: "PF", nome: "Mercado Aurora" });
  await entrar(page, c.email, { aguardarSaida: true });
  const foco = () => page.evaluate(() => `${document.activeElement?.tagName} ${document.activeElement?.getAttribute("role") ?? ""} ${(document.activeElement as HTMLElement)?.getAttribute("aria-label") ?? document.activeElement?.textContent?.slice(0, 40)}`);
  const campo = page.getByRole("textbox", { name: "Cliente", exact: true });
  await page.goto("/orcamentos/novo");
  await campo.click();
  await campo.press("Tab");
  await pausa(page, 600);
  nota("sem recentes, Tab foi para:", await foco());
  await campo.click();
  await campo.fill("Aurora");
  await page.getByRole("option", { name: /Mercado Aurora/ }).click();
  await page.goto("/orcamentos/novo");
  await campo.click();
  await pausa(page, 600);
  nota("opcoes abertas:", await page.getByRole("option").count());
  await campo.press("Tab");
  await pausa(page, 50);
  nota("com recentes, Tab foi para:", await foco());
  await pausa(page, 600);
  nota("com recentes, 600 ms depois o foco esta em:", await foco());
});
