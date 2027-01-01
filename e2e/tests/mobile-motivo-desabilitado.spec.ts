import { expect, test, type Locator, type Page } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { noCelular, parteDoMontador } from "./helpers/relatorios";

// UI-13: botão desabilitado com a razão só em `title` (dica de mouse) deixava quem usa toque sem saber o motivo.
// No toque o `Motivo` aparece abaixo do botão e o botão o referencia com aria-describedby; no computador o texto fica escondido e o `title` continua.
// Cobre 4 das 11 telas: Contagens, Conciliação bancária, Relatórios personalizados e Entregas (sem sinal).

const run = Date.now().toString(36);

async function confere(page: Page, botao: Locator, motivoId: string, textoTitle: string, isMobile: boolean) {
  await expect(botao).toBeDisabled();
  await expect(botao).toHaveAttribute("title", textoTitle);
  await expect(botao).toHaveAttribute("aria-describedby", motivoId);
  const motivo = page.locator(`#${motivoId}`);
  await expect(motivo).toHaveAttribute("role", "note");
  await expect(motivo).toContainText(textoTitle);
  if (isMobile) {
    await expect(motivo).toBeVisible();
    const b = await botao.boundingBox();
    expect(b!.height).toBeGreaterThanOrEqual(43);
    // o motivo não estoura a janela nem causa rolagem lateral
    const m = await motivo.boundingBox();
    const largura = page.viewportSize()!.width;
    expect(m!.x + m!.width).toBeLessThanOrEqual(largura + 1);
    await semRolagemLateral(page, { referencia: "janela", repetir: true });
  } else {
    await expect(motivo).toBeHidden();
  }
}

test("motivo da ação desabilitada: visível no toque, escondido no computador", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  // a regra é o toque (inclusive o tablet de 1024 px sem isMobile), não o isMobile
  const isMobile = perfil(info).toque;
  const ctx = await browser.newContext();
  const page = await ctx.newPage();
  try {
    const email = emailUnico("motivo", info);
    await cadastrarEmpresa(page, `Motivo ${run}`, email);
    const api = await apiLogada(page.request, email);

    // Contagens: contagem aberta sem nenhum item contado não pode ser fechada
    const c = await api.post("/contagens", { nome: `Sem itens ${run}` });
    await page.goto(`/estoque/contagens/${c.id}`);
    await confere(page, page.getByTestId("contagem-fechar"), "contagem-fechar-motivo", "Nenhum item contado ainda", isMobile);

    // Conciliação bancária: Open Finance aguarda decisão
    await page.goto("/financeiro/conciliacao");
    await confere(page, page.getByTestId("open-finance"), "open-finance-motivo", "Integração automática com o banco: aguarda decisão de fornecedor e custo", isMobile);

    // Relatórios personalizados: salvo e alterado, o agendamento pede para salvar antes
    await page.goto("/relatorios/personalizados/novo");
    await page.getByTestId("fonte-continuar").waitFor();
    await page.locator("[data-testid^='fonte-']:not([data-testid='fonte-continuar'])").first().click();
    await page.getByTestId("fonte-continuar").click();
    await page.getByTestId("pers-salvar").click();
    await page.getByTestId("pers-nome").fill(`Motivo ${run}`);
    await page.getByTestId("pers-salvar-confirmar").click();
    await expect(page.getByTestId("personalizado-titulo")).toContainText("Motivo", { timeout: 30_000 });
    const salveAntes = "Salve as alterações antes de agendar: o envio usa o relatório salvo.";
    const agendar = page.getByTestId("pers-agendar");
    if (noCelular(page)) {
      // CEL-16A: no celular o agendamento é uma linha de «Mais ações», com o motivo escrito dentro dela
      await page.getByTestId("pers-mais").click();
      await expect(agendar).toBeEnabled();
      await expect(agendar).not.toContainText(salveAntes);
      await parteDoMontador(page, "agrupar");
      await page.getByTestId("pers-total").check();
      await parteDoMontador(page, "resultado");
      await page.getByTestId("pers-mais").click();
      await expect(agendar).toBeDisabled();
      await expect(agendar.getByText(salveAntes)).toBeVisible();
      expect((await agendar.boundingBox())!.height).toBeGreaterThanOrEqual(43);
      await semRolagemLateral(page, { referencia: "janela", repetir: true });
    } else {
      await expect(agendar).toBeEnabled();
      await page.getByTestId("pers-total").check();
      await confere(page, agendar, "pers-agendar-motivo", salveAntes, isMobile);
    }

    // Entregas: sem sinal não monta carga
    await page.goto("/campo/entregas");
    await expect(page.getByTestId("entregas-nova")).toBeEnabled();
    await ctx.setOffline(true);
    await confere(page, page.getByTestId("entregas-nova"), "entregas-nova-motivo", "Sem conexão: a montagem da carga exige o sistema", isMobile);
    await ctx.setOffline(false);
  } finally {
    await ctx.close();
  }
});
