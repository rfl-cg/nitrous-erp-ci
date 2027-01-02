import { expect, test, type Page, type Response } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { semRolagemLateral } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";
import { hoje } from "./datas";
import { abrirLink } from "./helpers/pedido-celular";

// CRM-G12: «cliente abriu a proposta», modelo de proposta (capa, foto, condições) e «não rastrear». Roda no computador e nos perfis de toque.
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");

/** Rola a página (o sinal só sai depois de uma interação) até a resposta do sinal de abertura chegar. */
async function interagir(p: Page, resposta: Promise<Response>) {
  let chegou = false;
  void resposta.then(() => (chegou = true));
  await expect(async () => {
    await p.evaluate(() => window.dispatchEvent(new Event("scroll")));
    expect(chegou).toBe(true);
  }).toPass({ intervals: [250], timeout: 10_000 });
  return resposta;
}

test("link do orçamento avisa que o cliente abriu, mostra capa, foto e condições, e respeita não rastrear", async ({ page, browser }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const email = emailUnico("g12", info);
  await cadastrarEmpresa(page, "Proposta G12", email, { nome: "Admin G12" });
  const api = await apiLogada(page.request, email);
  const { post, get } = api;
  const headers = api.cabecalho;
  const cliente = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Proposta G12" });
  const lojas = await get("/lojas");
  const produto = await post("/produtos", { nome: "Produto Proposta G12", custo: "10,00", lojas: [{ loja_id: lojas[0].id, atual: "8" }] });
  const foto = await page.request.post(`/v1/produtos/${produto.id}/fotos`, { headers, multipart: { arquivo: { name: "p.png", mimeType: "image/png", buffer: PNG } } });
  expect(foto.ok(), await foto.text()).toBeTruthy();
  const cfg = await get("/vendas-config");
  const salvou = await page.request.put("/v1/vendas-config", { headers, data: { ...cfg, proposta_capa: true, proposta_capa_titulo: "Proposta para Cliente G12", proposta_capa_texto: "Obrigado pela confiança.", proposta_fotos: true, proposta_condicoes: "Entrega em até 5 dias úteis. Validade de 10 dias." } });
  expect(salvou.ok(), await salvou.text()).toBeTruthy();
  // data-real: o orçamento é de hoje
  const pedido = await post("/orcamentos", { cliente_id: cliente.id, data: hoje(), itens: [{ item_id: produto.id, quantidade: "2" }] });
  const visto = async () => (await get(`/orcamentos/${pedido.id}/visto`)) as { vezes: number; nao_rastrear: boolean };

  // o cliente abre o link em outro navegador (sem a marca de equipe): capa, foto e condições aparecem e a abertura é registrada
  // O servidor ignora HeadlessChrome como robô. As duas sessões simulam o navegador de um cliente.
  const userAgent = await page.evaluate(() => navigator.userAgent.replace("HeadlessChrome", "Chrome"));
  const visitante = await browser.newPage({ userAgent });
  const sinal = visitante.waitForResponse((r) => r.url().includes("/abertura") && r.request().method() === "POST");
  await visitante.goto(`/p/${pedido.token}`);
  await expect(visitante.getByTestId("proposta-capa")).toContainText("Proposta para Cliente G12");
  await expect(visitante.getByTestId("proposta-capa")).toContainText("Obrigado pela confiança.");
  await expect(visitante.getByTestId("proposta-condicoes")).toContainText("Entrega em até 5 dias úteis");
  await expect(visitante.locator(".doc .it-foto img")).toBeVisible();
  await semRolagemLateral(visitante, { referencia: "janela", tolerancia: 1, corpo: true, mensagem: "sem rolagem lateral" });
  expect((await visto()).vezes, "só carregar a página não conta").toBe(0);
  expect((await interagir(visitante, sinal)).status()).toBe(204);
  await expect.poll(async () => (await visto()).vezes).toBe(1);
  // reabrir na mesma sessão não conta de novo
  const sinalDeNovo = visitante.waitForResponse((r) => r.url().includes("/abertura"));
  await visitante.reload();
  await interagir(visitante, sinalDeNovo);
  expect((await visto()).vezes).toBe(1);
  await visitante.close();

  // o vendedor vê o «visto em» e liga o «não rastrear»
  await page.goto(`/orcamentos/${pedido.id}`);
  await abrirLink(page, info);
  const cartao = page.getByTestId("link-visto");
  await expect(cartao).toContainText("Aberto 1 vez");
  await page.getByRole("switch", { name: "Não rastrear este link" }).click();
  await expect(cartao).toContainText("Rastreio desativado");
  expect((await visto()).nao_rastrear).toBe(true);

  // com o rastreio desligado, uma sessão nova não é registrada
  const outro = await browser.newPage({ userAgent });
  const sinal2 = outro.waitForResponse((r) => r.url().includes("/abertura"));
  await outro.goto(`/p/${pedido.token}`);
  expect((await interagir(outro, sinal2)).status()).toBe(204);
  expect((await visto()).vezes).toBe(1);
  await outro.close();
});
