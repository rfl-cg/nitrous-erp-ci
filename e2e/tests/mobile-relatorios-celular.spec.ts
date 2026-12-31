import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral } from "./helpers/layout";
import { noCelular } from "./helpers/relatorios";

// CEL-16A: relatórios no celular. No tablet as telas são as do computador, então este arquivo só vale abaixo de 768 px.
test("hub com busca, filtros em folha e envio agendado que não se perde ao girar o aparelho", async ({ page, request }, info) => {
  test.skip(!noCelular(page), "as vistas de celular valem abaixo de 768 px");
  const { email, post } = await empresaPorApi(request, { prefixo: "rel.cel", empresa: "Relatórios no Celular", nome: "Admin Celular" }, info);
  await post("/clientes", { tipo_pessoa: "PF", nome: "Maria Aparecida dos Santos Albuquerque de Vasconcelos", documento: "52998224725" });
  await entrar(page, email, { aguardarSaida: true });

  await page.goto("/relatorios");
  await expect(page.getByTestId("relatorios-hub")).toBeVisible();
  await page.getByRole("searchbox").fill("aniversariantes");
  await page.getByTestId("relatorio-aniversariantes").click();
  await expect(page.getByRole("heading", { level: 1 })).toContainText(/Aniversariantes/);

  await page.getByTestId("rel-busca").click();
  await expect(page.getByTestId("rel-busca-painel")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("rel-busca-painel")).toBeHidden();

  await page.goto("/relatorios/cadastros/clientes");
  await expect(page.getByTestId("rel-tabela")).toContainText("Vasconcelos");
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page, { referencia: "janela", repetir: true });
  }
  await page.getByTestId("rel-agendar").click();
  await page.getByTestId("agendar-nome").fill("Clientes no celular");
  const tamanho = page.viewportSize()!;
  await page.setViewportSize({ width: 844, height: tamanho.width });
  await expect(page.getByTestId("agendar-nome")).toHaveValue("Clientes no celular");
  await page.setViewportSize(tamanho);
  await expect(page.getByTestId("agendar-nome")).toHaveValue("Clientes no celular");

  await page.goto("/relatorios/agendados");
  await expect(page.getByText("Nenhum envio agendado")).toBeVisible();
  await page.getByRole("button", { name: "Voltar" }).click();
  await expect(page).toHaveURL(/\/relatorios$/);
  await page.goto("/relatorios/personalizados");
  await expect(page.getByTestId("personalizado-novo")).toBeVisible();
  await semRolagemLateral(page, { referencia: "janela", repetir: true });
});
