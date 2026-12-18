import { entrar } from "./helpers/empresa";
import { base, cruzaMinimo, empresa, esperaAvisos, naoLidas } from "./helpers/notificacoes";
import { expect, test } from "@playwright/test";
import { semRolagemLateralTolerante } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// W-02: o sino do topo (selo, painel, marcar como lida) e a lista de notificações, no computador e em todos os perfis de toque.
// Os avisos nascem de eventos reais: uma saída de estoque que cruza o mínimo publica «estoque.abaixo_do_minimo», o despachante
// entrega ao consumidor «sino» em segundo plano e o aviso chega a quem tem permissão.



test("sino: selo, painel, marcar como lida, lista e preferências", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const email = `sino.${Date.now().toString(36)}.${info.project.name}@nitrous.test`;
  const c = await empresa(request, "Sino E2E", email);
  const detergente = await cruzaMinimo(c, "Detergente do Sino");
  await cruzaMinimo(c, "Sabão do Sino");
  await esperaAvisos(c, 2);

  await entrar(page, email, { exato: true, titulo: "Dona" });
  const toque = await page.evaluate(() => document.documentElement.dataset.ui !== "desktop");

  // selo com a contagem; o botão do sino tem alvo de toque de 44 px no celular e no tablet
  const sino = page.getByTestId("sino");
  await expect(page.getByTestId("sino-selo")).toHaveText("2");
  await expect(sino).toHaveAccessibleName(/2 não lidas/);
  const caixa = (await sino.boundingBox())!;
  if (toque) {
    expect(caixa.width).toBeGreaterThanOrEqual(43.5);
    expect(caixa.height).toBeGreaterThanOrEqual(43.5);
  }

  // painel: os dois avisos, dentro da tela, sem depender de passar o mouse
  await sino.click();
  const painel = page.getByTestId("sino-painel");
  await expect(painel).toBeVisible();
  await expect(painel.getByTestId("sino-aviso")).toHaveCount(2);
  await expect(painel.getByText("Abaixo do mínimo: Detergente do Sino")).toBeVisible();
  await expect(painel.getByText(/Saldo 4 contra mínimo de 5 na /).first()).toBeVisible();
  await expect(page.getByTestId("sino-novas")).toHaveText("2 novas");
  const dentro = await painel.boundingBox();
  const largura = page.viewportSize()!.width;
  expect(dentro!.x).toBeGreaterThanOrEqual(-1);
  expect(dentro!.x + dentro!.width).toBeLessThanOrEqual(largura + 1);

  // abas: Fiscal não tem nada; Estoque tem os dois
  await painel.getByRole("tab", { name: "Fiscal" }).click();
  await expect(painel.getByTestId("sino-vazio")).toBeVisible();
  await painel.getByRole("tab", { name: "Estoque" }).click();
  await expect(painel.getByTestId("sino-aviso")).toHaveCount(2);

  // abrir um aviso: marca como lido (o selo cai para 1) e leva à tela do produto
  await painel.getByText("Abaixo do mínimo: Detergente do Sino").click();
  await expect(page).toHaveURL(new RegExp(`/itens/produtos/${detergente}`));
  await expect(page.getByTestId("sino-selo")).toHaveText("1");
  expect(await naoLidas(c)).toBe(1);

  // a lista completa: grupos por dia, não lidas em destaque, filtros
  await page.goto("/notificacoes");
  await expect(page.getByRole("heading", { level: 1, name: "Notificações" })).toBeVisible();
  await expect(page.getByTestId("notif-aviso")).toHaveCount(2);
  await expect(page.getByRole("heading", { level: 2, name: "Hoje" })).toBeVisible();
  await expect(page.getByTestId("notif-contagem")).toContainText("2 avisos · guardados por 90 dias");
  await expect(page.locator('[data-testid="notif-aviso"][data-lida="false"]')).toHaveCount(1);
  await page.getByTestId("notif-nao-lidas").click();
  await expect(page.getByTestId("notif-aviso")).toHaveCount(1);
  await page.getByTestId("notif-nao-lidas").click();
  await page.getByTestId("notif-busca").fill("Sabão");
  await expect(page.getByTestId("notif-aviso")).toHaveCount(1);
  await expect(page.getByTestId("notif-aviso")).toContainText("Sabão do Sino");
  await page.getByTestId("notif-busca").fill("não existe");
  await expect(page.getByText("Nenhum aviso com esses filtros")).toBeVisible();
  await page.getByTestId("notif-busca").fill("");
  await expect(page.getByTestId("notif-aviso")).toHaveCount(2);
  await semRolagemLateralTolerante(page);

  // marcar a que falta como lida pela lista: o selo some
  const marcar = page.getByTestId("notif-marcar-lida");
  await expect(marcar).toHaveCount(1);
  if (toque) expect((await marcar.boundingBox())!.height).toBeGreaterThanOrEqual(43.5);
  await marcar.click();
  await expect(page.getByTestId("sino-selo")).toHaveCount(0);
  await expect(page.locator('[data-testid="notif-aviso"][data-lida="false"]')).toHaveCount(0);

  // «marcar todas como lidas» pede confirmação quando são vários
  await cruzaMinimo(c, "Esponja do Sino");
  await cruzaMinimo(c, "Pano do Sino");
  await esperaAvisos(c, 2);
  await page.goto("/");
  await expect(page.getByTestId("sino-selo")).toHaveText("2");
  await page.getByTestId("sino").click();
  await page.getByTestId("sino-marcar-todas").click();
  await expect(page.getByText("Marcar 2 avisos como lidos?")).toBeVisible();
  await page.getByRole("button", { name: "Marcar como lidos", exact: true }).click();
  await expect(page.getByTestId("sino-selo")).toHaveCount(0);
  expect(await naoLidas(c)).toBe(0);

  // preferências: o aviso comum se desliga; o crítico fica travado
  await page.goto("/notificacoes/preferencias");
  await expect(page.getByRole("heading", { level: 1, name: "Preferências de notificações" })).toBeVisible();
  const critico = page.getByTestId("pref-nota_rejeitada");
  await expect(critico).toContainText("Aviso crítico: o sino não pode ser desligado");
  await expect(critico.getByRole("switch")).toHaveAttribute("aria-checked", "true");
  const minimo = page.getByTestId("pref-estoque_minimo").getByRole("switch");
  await expect(minimo).toHaveAttribute("aria-checked", "true");
  if (toque) expect((await minimo.boundingBox())!.height).toBeGreaterThanOrEqual(43.5);
  await minimo.click();
  await expect(minimo).toHaveAttribute("aria-checked", "false");
  await page.getByTestId("pref-salvar").click();
  await expect(page.getByText("Preferências salvas.")).toBeVisible();
  const pref = (await (await request.get(base + "/v1/notificacoes/preferencias", { headers: c.h })).json()).avisos.find((a: { chave: string }) => a.chave === "estoque_minimo");
  expect(pref.sino).toBe(false);
  await semRolagemLateralTolerante(page);

  // com o aviso desligado, o próximo cruzamento do mínimo não chega ao sino
  const id = await cruzaMinimo(c, "Rodo do Sino");
  await expect.poll(async () => (await (await request.get(base + "/v1/eventos?agregado_id=" + id, { headers: c.h })).json()).total, { timeout: 20_000 }).toBeGreaterThan(0);
  await page.waitForTimeout(5000);
  expect(await naoLidas(c)).toBe(0);

  // restaurar o padrão volta a ligar
  await page.getByTestId("pref-restaurar").click();
  await expect(page.getByText("Padrão restaurado: cada aviso volta ao ligado ou desligado de fábrica.")).toBeVisible();
  await expect(page.getByTestId("pref-estoque_minimo").getByRole("switch")).toHaveAttribute("aria-checked", "true");
});
