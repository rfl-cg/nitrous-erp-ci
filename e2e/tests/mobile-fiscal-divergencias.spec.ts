import { expect, test, type Page } from "@playwright/test";
import { medirLayout } from "./helpers/layout";
import { painelPronto } from "./helpers/esperas";
import { cadastrarEmpresa } from "./helpers/empresa";
import { abrirPaginaVigiada, fecharSemErros } from "./helpers/erros-pagina";

// CT-08b: Fiscal › Divergências (cadastro fiscal antes do SPED). Roda em desktop e em todos os perfis de toque (mobile-*.spec.ts).
// As regras de cada divergência são testadas em Go (mesma função do SPED); aqui vale a tela: abre pelo menu, filtros, estado vazio e layout.

const run = Date.now().toString(36);

test.describe.serial("Fiscal: divergências do cadastro fiscal", () => {
  let page: Page;
  let erros: string[];

  test.beforeAll(async ({ browser }, info) => {
    ({ page, erros } = await abrirPaginaVigiada(browser));
    const projeto = info.project.name.replace(/[^a-z0-9]/g, "");
    await cadastrarEmpresa(page, `Mercado Diverg ${projeto} ${run}`, `diverg.${projeto}.${run}@nitrous.test`, { nome: "Admin Diverg" });
    await painelPronto(page);
  });
  const layout = (toque: boolean) => medirLayout(page, toque ? {} : { navegacao: ".nada-de-alvo" });
  test.afterAll(async () => {
    await fecharSemErros(page, erros);
  });

  test("a tela abre, mostra o resumo e cabe na janela", async ({ isMobile }) => {
    await page.goto("/fiscal/divergencias");
    await expect(page.getByRole("heading", { level: 1, name: "Divergências do cadastro fiscal" })).toBeVisible();
    await expect(page.getByTestId("dv-resumo")).toBeVisible();
    // empresa nova: a loja ainda não tem CNPJ, IE nem município fiscal, e não há contador conectado (registro 0100). A coleta é a
    // mesma do SPED (LEFT JOIN em fiscal_lojas), então a tela lista essas pendências; o estado vazio fica para o teste Go.
    await expect(page.getByTestId("dv-total")).not.toHaveText("0");
    await expect(page.getByText("O CNPJ da loja é inválido ou está vazio", { exact: false }).first()).toBeVisible();
    await expect(page.getByText("Nenhuma divergência no cadastro fiscal deste mês.")).toHaveCount(0);
    await expect(page.getByTestId("dv-csv")).toBeEnabled();
    expect(await layout(isMobile)).toEqual([]);
  });

  test("os filtros de mês e loja respondem sem erro", async ({ isMobile }) => {
    await page.goto("/fiscal/divergencias");
    const resposta = page.waitForResponse((r) => new URL(r.url()).pathname === "/v1/fiscal/divergencias" && new URL(r.url()).searchParams.get("competencia") === "2026-01");
    await page.getByTestId("dv-mes").fill("2026-01");
    expect((await resposta).status()).toBe(200);
    await expect(page.getByTestId("dv-total")).toHaveText(/^\d+$/);
    await expect(page.getByTestId("dv-loja")).toBeVisible();
    expect(await layout(isMobile)).toEqual([]);
  });
});
