import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// ROB-22: sem internet a casca mostra a faixa «Sem conexão», uma gravação mostra o texto de rede (e não o genérico) e, ao voltar, a faixa some.
// Computador e os perfis de toque; sem amarrar a asserção ao nome do perfil.
test("sem conexão: faixa na casca, texto de rede ao salvar e volta sozinha", async ({ page, context }, info) => {
  test.setTimeout(TEMPO.fluxo);
  await cadastrarEmpresa(page, "Rede E2E", emailUnico("rede", info), { nome: "Admin Rede", senha: "senha-forte-123" });

  await page.goto("/cadastros/auxiliares");
  await expect(page.getByRole("heading", { level: 1 }).first()).toBeVisible();
  const faixa = page.getByTestId("faixa-sem-conexao");
  await expect(faixa).toBeHidden();
  await page.getByRole("button", { name: "Novo tipo de contato" }).click();
  const modal = page.getByRole("dialog", { name: "Novo tipo de contato" });
  await modal.getByLabel("Nome").fill("Telegram rede");

  await context.setOffline(true);
  await expect(faixa).toBeVisible();
  await expect(faixa).toContainText("Sem conexão. Verificando…");
  const caixa = await faixa.boundingBox();
  expect(caixa!.x).toBeGreaterThanOrEqual(0);
  expect(caixa!.x + caixa!.width).toBeLessThanOrEqual(page.viewportSize()!.width);
  const cabecalho = await page.locator("header.top").boundingBox();
  expect(caixa!.y, "a faixa não cobre o cabeçalho").toBeGreaterThanOrEqual(cabecalho!.y + cabecalho!.height);
  await semRolagemLateral(page);

  await modal.getByRole("button", { name: "Salvar", exact: true }).click();
  await expect(page.getByText(/Sem conexão com o servidor\. Confira a internet/)).toBeVisible();
  await expect(page.getByText("Não foi possível salvar.")).toHaveCount(0);

  await context.setOffline(false);
  await expect(faixa).toContainText("Conexão restabelecida");
  await expect(faixa).toBeHidden({ timeout: 8000 });
});
