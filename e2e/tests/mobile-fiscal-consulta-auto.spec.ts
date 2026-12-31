import { expect, test, type Page } from "@playwright/test";
import { apiLogada, cadastrarEmpresa } from "./helpers/empresa";
import { verificaLayout } from "./helpers/layout";
import { painelPronto } from "./helpers/esperas";
import { cnpjUnico, configFiscal } from "./helpers/nfse";
import { abrirPaginaVigiada, fecharSemErros } from "./helpers/erros-pagina";

// FIS-04: ciência automática por loja (desligada por padrão) e os avisos do sino da consulta agendada. Roda em desktop e em todos os
// perfis de toque (mobile-*.spec.ts). A API do E2E usa o emissor simulado, sem agendador: a rodada sai por
// POST /fiscal/notas-compras/consulta-automatica/rodar (só existe com o emissor simulado). Nada vai à SEFAZ. A falha de 3 rodadas seguidas
// não dá para provocar no emissor simulado: ela é coberta pelo teste Go (TestFiscalConsultaAlertaDaTerceiraFalhaEVolta); aqui o E2E confere
// que os dois tipos de aviso aparecem nas preferências do sino.

const run = Date.now().toString(36);
const SWITCH_CIENCIA = "Manifestar ciência automaticamente";

test.describe.serial("Fiscal: ciência automática da consulta agendada", () => {
  let page: Page;
  let api: Awaited<ReturnType<typeof apiLogada>>;
  let erros: string[];

  test.beforeAll(async ({ browser }, info) => {
    ({ page, erros } = await abrirPaginaVigiada(browser));
    const projeto = info.project.name.replace(/[^a-z0-9]/g, "");
    const email = `cienciaauto.${projeto}.${run}@nitrous.test`;
    await cadastrarEmpresa(page, `Mercado Ciencia ${projeto} ${run}`, email);
    await painelPronto(page);
    api = await apiLogada(page.request, email);
    // CNPJ próprio: o intervalo da consulta na SEFAZ é do CNPJ, e outro spec com o CNPJ_LOJA deixaria esta loja esperando a hora
    await api.put("/fiscal/config", configFiscal("Mercado Ciencia Ltda", "Mercado Ciencia", cnpjUnico()));
  });
  test.afterAll(async () => {
    await fecharSemErros(page, erros);
  });

  test("a ciência automática vem desligada e liga pela configuração da loja", async ({ isMobile }) => {
    expect((await api.get("/fiscal/config")).ciencia_automatica).toBe(false);
    await page.goto("/fiscal/auxiliares");
    await page.getByRole("tab", { name: "Configurações" }).click();
    await expect(page.getByRole("heading", { name: "Notas de compras na SEFAZ" })).toBeVisible();
    const chave = page.getByRole("switch", { name: SWITCH_CIENCIA });
    await expect(chave).toBeVisible();
    await expect(chave).toHaveAttribute("aria-checked", "false");
    await expect(page.getByText(/ato fiscal em nome da loja e não pode ser desfeita/)).toBeVisible();
    await verificaLayout(page, isMobile ? {} : { navegacao: ".nada-de-alvo" });
    await chave.click();
    await expect(chave).toHaveAttribute("aria-checked", "true");
    await page.getByTestId("salvar-config-fiscal").click();
    await expect(page.getByText("Configurações fiscais salvas")).toBeVisible();
    expect((await api.get("/fiscal/config")).ciencia_automatica).toBe(true);
    await page.reload();
    await page.getByRole("tab", { name: "Configurações" }).click();
    await expect(page.getByRole("switch", { name: SWITCH_CIENCIA })).toHaveAttribute("aria-checked", "true");
  });

  test("a rodada manifesta a ciência da nota que chegou em resumo", async () => {
    await api.post("/fiscal/notas-compras/consulta-automatica/rodar", {});
    await page.goto("/fiscal/notas-compras");
    const linha = page.getByTestId("linha-nota-compra").filter({ hasText: "FORNECEDOR SIMULADO" });
    await expect(linha).toBeVisible();
    await expect(linha).toContainText("Ciência");
    // idempotente: outra rodada não repete a manifestação
    await api.post("/fiscal/notas-compras/consulta-automatica/rodar", {});
    const lista = await api.get("/fiscal/notas-compras?situacao=ciencia");
    expect(lista.items.length).toBeGreaterThan(0);
  });

  test("os avisos da consulta aparecem nas preferências do sino", async ({ isMobile }) => {
    await page.goto("/notificacoes/preferencias");
    await expect(page.getByRole("heading", { level: 1, name: "Preferências de notificações" })).toBeVisible();
    const fiscal = page.getByRole("region", { name: "Fiscal" });
    await expect(fiscal.getByText("Falha na consulta de notas de compras")).toBeVisible();
    await expect(fiscal.getByText("Consulta de notas de compras restabelecida")).toBeVisible();
    await verificaLayout(page, isMobile ? {} : { navegacao: ".nada-de-alvo" });
  });
});
