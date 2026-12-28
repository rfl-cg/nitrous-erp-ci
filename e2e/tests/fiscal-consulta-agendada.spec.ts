import { expect, test, type Page } from "@playwright/test";
import { configFiscal } from "./helpers/nfse";
import { apiLogada, cadastrarEmpresa } from "./helpers/empresa";
import { abrirPaginaVigiada, fecharSemErros } from "./helpers/erros-pagina";

// Etapa 5 (X-05c) — consulta agendada das notas de compras: a opção por loja e o texto da última consulta automática.
// A API do E2E roda com NITROUS_FISCAL_EMISSOR=simulado e sem agendador (NITROUS_DFE_INTERVALO_MIN=0): a rodada é disparada
// por POST /fiscal/notas-compras/consulta-automatica/rodar, que só existe com o emissor simulado. Nada vai à SEFAZ.

const run = Date.now().toString(36);
const EMAIL = `agendada.${run}@nitrous.test`;
const SWITCH = "Consultar automaticamente as notas de compras";

test.describe.serial("Consulta agendada das notas de compras", () => {
  let page: Page;
  let api: Awaited<ReturnType<typeof apiLogada>>;
  let erros: string[];

  test.beforeAll(async ({ browser }) => {
    ({ page, erros } = await abrirPaginaVigiada(browser));
  });
  test.afterAll(async () => {
    await fecharSemErros(page, erros);
  });

  test("prepara a empresa e a loja com CNPJ", async () => {
    await cadastrarEmpresa(page, `Mercado Agendada ${run}`, EMAIL);
    api = await apiLogada(page.request, EMAIL);
    await api.put("/fiscal/config", configFiscal("Mercado Agendada Ltda", "Mercado Agendada"));
  });

  test("antes da primeira rodada a tela diz que ainda não rodou", async () => {
    await page.goto("/fiscal/notas-compras");
    await expect(page.getByRole("heading", { level: 1, name: "Notas de compras" })).toBeVisible();
    await expect(page.getByTestId("consulta-auto")).toContainText(/Consulta automática ativada/);
    await expect(page.getByTestId("consulta-auto")).not.toContainText("Última consulta automática");
  });

  test("a rodada traz a nota e a tela mostra a última consulta automática", async () => {
    await api.post("/fiscal/notas-compras/consulta-automatica/rodar", {});
    await page.goto("/fiscal/notas-compras");
    await expect(page.getByTestId("consulta-auto")).toContainText(/Última consulta automática: .+ — \d+ documentos? novos?/);
    await expect(page.getByTestId("linha-nota-compra").filter({ hasText: "FORNECEDOR SIMULADO" })).toBeVisible();
  });

  test("a opção da loja desliga e liga a consulta automática", async () => {
    await page.goto("/fiscal/auxiliares");
    await page.getByRole("tab", { name: "Configurações" }).click();
    await expect(page.getByRole("heading", { name: "Notas de compras na SEFAZ" })).toBeVisible();
    const chave = page.getByRole("switch", { name: SWITCH });
    await expect(chave).toHaveAttribute("aria-checked", "true");
    await chave.click();
    await expect(chave).toHaveAttribute("aria-checked", "false");
    await page.getByTestId("salvar-config-fiscal").click();
    await expect(page.getByText("Configurações fiscais salvas")).toBeVisible();

    await page.goto("/fiscal/notas-compras");
    await expect(page.getByTestId("consulta-auto")).toContainText("Consulta automática desativada nesta loja");
    expect((await api.get("/fiscal/config")).consulta_automatica).toBe(false);

    await page.goto("/fiscal/auxiliares");
    await page.getByRole("tab", { name: "Configurações" }).click();
    const chave2 = page.getByRole("switch", { name: SWITCH });
    await expect(chave2).toHaveAttribute("aria-checked", "false");
    await chave2.click();
    await page.getByTestId("salvar-config-fiscal").click();
    await expect(page.getByText("Configurações fiscais salvas")).toBeVisible();
    await page.goto("/fiscal/notas-compras");
    await expect(page.getByTestId("consulta-auto")).toContainText(/Última consulta automática: .+ — \d+ documentos? novos?/);
  });

  test("a chave «EFD obrigatória» liga e desliga na configuração do Simples", async () => {
    await page.goto("/fiscal/auxiliares");
    await page.getByRole("tab", { name: "Configurações" }).click();
    await expect(page.getByRole("heading", { name: "SPED EFD ICMS/IPI" })).toBeVisible();
    const chave = page.getByRole("switch", { name: "EFD obrigatória nesta loja" });
    await expect(chave).toHaveAttribute("aria-checked", "false");
    await chave.click();
    await page.getByTestId("salvar-config-fiscal").click();
    await expect(page.getByText("Configurações fiscais salvas")).toBeVisible();
    expect((await api.get("/fiscal/config")).efd_obrigatoria).toBe(true);
    await api.put("/fiscal/config", { ...configFiscal("Mercado Agendada Ltda", "Mercado Agendada"), efd_obrigatoria: false });
    expect((await api.get("/fiscal/config")).efd_obrigatoria).toBe(false);
  });
});
