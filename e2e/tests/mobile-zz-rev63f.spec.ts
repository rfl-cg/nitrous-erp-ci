import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// Sonda da revisão: prova a menor correção para a faixa que ficava aberta no toque.
const botao = (page: Page) => page.getByTestId("loja-atual");
const aberta = (page: Page) => page.locator(".pop.faixa.open");
const log = (info: TestInfo, chave: string, valor: unknown) => console.log(`REV63F ${info.project.name} ${chave} ${JSON.stringify(valor)}`);
const pausa = (page: Page, ms = 500) => page.evaluate((ms) => new Promise((ok) => setTimeout(ok, ms)), ms);
const estado = async (page: Page) => ({ faixa: await aberta(page).count(), url: new URL(page.url()).pathname, folha: await page.locator(".sheet-overlay").count(), gaveta: await page.locator(".gv-raiz.aberta").count() });
const comecar = async (page: Page) => {
  await page.goto("/cadastros/clientes");
  await expect(botao(page)).toBeVisible();
  await page.goto("/");
  await expect(botao(page)).toBeVisible();
  await pausa(page, 700);
  await botao(page).tap();
  await expect(aberta(page)).toHaveCount(1);
  await pausa(page);
};

test("sonda F: botões do topo fecham a faixa no toque e o histórico continua certo", async ({ page, request }, info) => {
  test.skip(!info.project.use.hasTouch, "só toque");
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const api = await empresaPorApi(request, { prefixo: "sondaf", empresa: "Alfa Sonda", nome: "Admin Sonda" }, info);
  await request.post("/v1/lojas", { headers: api.cabecalho, data: { nome: "Beta Sonda" } });
  await entrar(page, api.email, { aguardarSaida: true });
  for (const [nome, sel] of [["busca", '[data-testid="busca-global"]'], ["sino", '.top-right button[aria-label^="Notifica"]'], ["ia", '[data-testid="assistente-ia"]']] as const) {
    await comecar(page);
    await page.locator(sel).first().tap();
    await pausa(page, 800);
    const depois = await estado(page);
    log(info, `${nome}`, depois);
    expect.soft(depois.faixa, `faixa depois de ${nome}`).toBe(0);
    expect.soft(depois.folha, `folha de ${nome}`).toBe(1);
    await page.goBack();
    await pausa(page, 900);
    const voltou = await estado(page);
    log(info, `${nome}+voltar`, voltou);
    expect.soft(voltou, `voltar fecha a folha de ${nome}`).toEqual({ faixa: 0, url: "/", folha: 0, gaveta: 0 });
    await page.goBack();
    await pausa(page, 900);
    const voltou2 = await estado(page);
    log(info, `${nome}+voltar2`, voltou2);
    expect.soft(voltou2.url, "o segundo Voltar sai da tela").toBe("/cadastros/clientes");
  }
  await comecar(page);
  await page.getByTestId("menu-gaveta").tap();
  await pausa(page);
  log(info, "menu", await estado(page));
  await page.locator("#gaveta .gv-it").filter({ hasText: "Cadastros" }).tap();
  await page.locator("#gaveta .gv-sub:visible").first().tap();
  await pausa(page, 900);
  const navegou = await estado(page);
  log(info, "navegou", navegou);
  expect.soft(navegou.faixa, "faixa depois de navegar").toBe(0);
  await page.goBack();
  await pausa(page, 900);
  log(info, "navegou+voltar", await estado(page));
  expect.soft(new URL(page.url()).pathname).toBe("/");
  await comecar(page);
  await botao(page).tap();
  await pausa(page);
  expect.soft((await estado(page)).faixa, "o próprio botão fecha").toBe(0);
});
