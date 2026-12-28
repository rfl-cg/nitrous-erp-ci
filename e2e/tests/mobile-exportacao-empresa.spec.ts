import { empresaPorApi } from "./helpers/api-empresa";
import { SENHA, entrar } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";

// EXP-01: Configurações › Segurança › Exportar dados. O administrador reconfirma a senha, a exportação sai em segundo plano e a tela mostra
// «Pronta» com o botão de baixar. Roda no computador e nos perfis de toque (o nome mobile-*.spec.ts liga os três).

test("exportação dos dados da empresa: pedir com a senha e ver a exportação pronta", async ({ page, request }, info) => {
  const { email } = await empresaPorApi(request, { prefixo: "exportacao", empresa: "Exportação E2E", nome: "Dono Exportação", base }, info);
  await entrar(page, email, { exato: true, titulo: "Dono" });

  await page.goto("/configuracoes/seguranca?aba=exportar");
  await expect(page.getByRole("heading", { level: 1, name: "Segurança" })).toBeVisible();
  await expect(page.getByRole("tab", { name: "Exportar dados", selected: true })).toBeVisible();
  await expect(page.getByText("Nenhuma exportação ainda")).toBeVisible();
  await verificaLayout(page, { minimo: perfil(info).toque ? 44 : 0, formularios: true });

  // senha errada: o modal fica aberto e explica
  await page.getByTestId("exp-pedir").click();
  await page.getByTestId("exp-senha").fill("senha-errada-xyz");
  await page.getByTestId("exp-confirmar").click();
  await expect(page.getByTestId("exp-form")).toBeVisible();
  await expect(page.getByTestId("exp-lista").getByRole("listitem")).toHaveCount(0);

  // senha certa: a exportação sai e fica pronta, com o tamanho, a validade e o botão de baixar
  await page.getByTestId("exp-senha").fill(SENHA);
  await page.getByTestId("exp-confirmar").click();
  await expect(page.getByText("Exportação iniciada.")).toBeVisible();
  const pronta = page.getByTestId("exp-pronta");
  const falhou = page.getByTestId("exp-falhou");
  await expect(pronta.or(falhou)).toHaveCount(1, { timeout: 60_000 });
  expect(await falhou.allInnerTexts(), "a exportação falhou: o motivo vem na linha da lista").toEqual([]);
  await expect(pronta).toHaveCount(1);
  await expect(pronta).toContainText("Pronta");
  await expect(pronta).toContainText("SHA-256");
  await expect(page.getByTestId("exp-baixar")).toBeVisible();
  // uma por dia: o botão de pedir fica desligado
  await expect(page.getByTestId("exp-pedir")).toBeDisabled();
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo: perfil(info).toque ? 44 : 0 });
});
