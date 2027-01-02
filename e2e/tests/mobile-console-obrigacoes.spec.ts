import { expect, test } from "@playwright/test";
import { conferirLayout, criarDono, entrarNoConsole, irPara } from "./helpers/console";
import { TEMPO } from "./helpers/tempos";

// CD-46: agenda de obrigações do console. O banco é comum aos perfis: cada um registra e exclui a própria obrigação, com data distante.
const run = Date.now().toString(36);

test("agenda de obrigações: registrar, concluir a recorrente e excluir", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  await irPara(page, /^Agenda de obrigações$/);
  await expect(page.getByRole("heading", { level: 1, name: "Agenda de obrigações" })).toBeVisible();

  const nome = `Obrigação de teste ${info.project.name} ${run} com um título bem comprido para conferir a quebra de linha`;
  await page.getByRole("button", { name: "Registrar obrigação" }).click();
  const janela = page.getByRole("dialog", { name: "Registrar obrigação" });
  await janela.getByLabel("Nome da obrigação").fill(nome);
  await janela.getByLabel("Responsável").fill("Responsável de teste");
  await janela.getByLabel("Vencimento").fill("2099-01-31");
  await janela.getByLabel("Repetição").selectOption("mensal");
  await janela.getByLabel(/^Motivo/).fill("Registro da obrigação no teste");
  await janela.getByRole("button", { name: "Salvar" }).click();
  await expect(janela).toBeHidden();
  const linha = page.getByRole("list", { name: "Obrigações" }).getByRole("listitem").filter({ hasText: nome });
  await expect(linha).toContainText("Vencimento 31/01/2099");
  await expect(linha).toContainText("Mensal");

  await conferirLayout(page, info, "agenda de obrigações");
  for (const tema of ["light", "dark"]) await page.screenshot({ path: `test-results/telas/cd46-${info.project.name}-obrigacoes-${tema}.png`, fullPage: true, animations: "disabled" });

  await linha.getByRole("button", { name: /^Concluir:/ }).click();
  const concluir = page.getByRole("dialog", { name: "Concluir obrigação" });
  await concluir.getByLabel(/^Motivo/).fill("Obrigação cumprida no teste");
  await concluir.getByRole("button", { name: "Concluir obrigação" }).click();
  await expect(linha).toContainText("Vencimento 28/02/2099");

  await linha.getByRole("button", { name: /^Excluir:/ }).click();
  const excluir = page.getByRole("dialog", { name: "Excluir registro" });
  await excluir.getByLabel(/^Motivo/).fill("Limpeza do registro de teste");
  await excluir.getByRole("button", { name: "Excluir registro" }).click();
  await expect(linha).toHaveCount(0);
});
