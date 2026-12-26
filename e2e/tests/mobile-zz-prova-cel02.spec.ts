import { expect, test } from "@playwright/test";
import { usarServidorDeDesenvolvimento } from "./helpers/ambiente";
import { perfil } from "./helpers/perfil";

const quadros = (page: import("@playwright/test").Page, n: number) => page.evaluate((q) => new Promise<void>((ok) => {
  const passo = (r: number) => (r ? requestAnimationFrame(() => passo(r - 1)) : ok());
  passo(q);
}), n);

usarServidorDeDesenvolvimento(test);
test.beforeEach(({}, info) => test.skip(!perfil(info).toque, "só toque"));

test("prova: voltar da ficha mostra a mesma linha", async ({ page }) => {
  await page.goto("/moldes-celular.html#/lista");
  await expect(page.getByRole("heading", { level: 1, name: "Contas a receber" })).toBeVisible({ timeout: 30_000 });
  const linhas = page.getByTestId("conta");
  // carrega todas as páginas
  for (let i = 0; i < 20 && (await linhas.count()) < 90; i++) {
    await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
    await quadros(page, 25);
  }
  expect(await linhas.count()).toBe(90);
  // desce como a pessoa, pintando cada linha no caminho
  for (let i = 0; i < 70; i += 4) {
    await linhas.nth(i).evaluate((e) => e.scrollIntoView({ block: "start" }));
    await quadros(page, 6);
  }
  await page.evaluate(() => window.scrollTo(0, 0));
  await quadros(page, 18);
  for (let i = 0; i <= 60; i += 4) {
    await linhas.nth(i).evaluate((e) => e.scrollIntoView({ block: "center" }));
    await quadros(page, 6);
  }
  await quadros(page, 25);
  const alvo = linhas.nth(60);
  const medir = () => alvo.evaluate((e) => ({ top: Math.round(e.getBoundingClientRect().top), y: Math.round(window.scrollY), alto: document.documentElement.scrollHeight }));
  const antes = await medir();
  const alturas = await linhas.evaluateAll((els) => els.slice(0, 60).map((e) => Math.round((e.closest("li") ?? e).getBoundingClientRect().height)));
  await alvo.locator("button, a").first().or(alvo).first().click();
  await expect(page.getByRole("heading", { level: 1, name: "Contas a receber" })).toBeHidden();
  await page.goBack();
  await expect(page.getByRole("heading", { level: 1, name: "Contas a receber" })).toBeVisible();
  await quadros(page, 218);
  const depois = await medir();
  console.log("PROVA-CEL02", JSON.stringify({ antes, depois, alturas }));
  expect(Math.abs(depois.top - antes.top), JSON.stringify({ antes, depois })).toBeLessThanOrEqual(8);
});
