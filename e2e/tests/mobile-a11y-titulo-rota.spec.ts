import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { irPara } from "./helpers/navegacao";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// A11Y-09: título da aba por tela, «Pular para o conteúdo» e foco no conteúdo na troca de rota.
// Roda no computador e em todos os perfis de toque; o perfil vem da janela e do toque (isMobile), não do nome do projeto.
// As telas de impressão ficam fora da casca e mantêm o título delas (conferido no teste de unidade `titulo-rota.test.mjs`).

const run = Date.now().toString(36);

test("título por tela, link «Pular para o conteúdo» e foco do conteúdo na troca de rota", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { toque } = perfil(info);
  const email = emailUnico("titulo.rota", info);
  await cadastrarEmpresa(page, `Titulo Rota E2E ${info.project.name} ${run}`, email, { nome: "Admin Titulo" });

  const status = page.getByTestId("anuncio-rota");
  const conteudo = page.locator("main#conteudo");

  // Início: título da tela e sem foco movido na primeira carga
  await expect(page).toHaveTitle(/ · Nitrous ERP$/);
  const inicio = await page.title();
  await expect(conteudo).not.toBeFocused();

  // Vendas > Orçamentos e Financeiro > Contas a pagar: cada tela tem o seu título, o foco vai ao conteúdo e a região de status diz a tela
  await irPara(page, toque, "Vendas", "Orçamentos");
  await expect(page).toHaveTitle(/Orçamentos · Nitrous ERP$/);
  if (!toque) await expect(conteudo).toBeFocused(); // no toque a gaveta devolve o foco ao botão «Abrir menu» (useLayer) e esse retorno vence
  await expect(status).toContainText("Orçamentos");
  const vendas = await page.title();

  await irPara(page, toque, "Financeiro", "Contas a pagar");
  await expect(page).toHaveTitle(/Contas a pagar · Nitrous ERP$/);
  if (!toque) await expect(conteudo).toBeFocused(); // no toque a gaveta devolve o foco ao botão «Abrir menu» (useLayer) e esse retorno vence
  await expect(status).toContainText("Contas a pagar");
  expect(new Set([inicio, vendas, await page.title()]).size).toBe(3);

  // «voltar» do navegador troca o título, mas não rouba o foco
  await page.getByRole("heading", { level: 1 }).first().focus().catch(() => {});
  await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur());
  await page.goBack();
  await expect(page).toHaveTitle(/Orçamentos · Nitrous ERP$/);
  await expect(conteudo).not.toBeFocused();

  // Teclado: a partir de um carregamento novo, o primeiro Tab cai no link, que só aparece com foco, e Enter leva o foco ao conteúdo
  await page.goto("/orcamentos");
  await expect(page).toHaveTitle(/Orçamentos · Nitrous ERP$/);
  const pular = page.getByRole("link", { name: "Pular para o conteúdo" });
  await page.keyboard.press("Tab");
  await expect(pular).toBeFocused();
  // o link desliza para a tela em 120 ms (transição): confere a caixa depois que ela termina
  await expect.poll(async () => { const caixa = await pular.boundingBox(); return !!caixa && caixa.y >= 0 && caixa.x >= 0; }).toBe(true);
  await page.keyboard.press("Enter");
  await expect(conteudo).toBeFocused();
  await expect(page).toHaveURL(/\/orcamentos$/);
  await semRolagemLateral(page);
});
