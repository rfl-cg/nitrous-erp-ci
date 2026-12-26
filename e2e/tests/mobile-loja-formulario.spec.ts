import { expect, test, type APIRequestContext, type Page, type TestInfo } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { semRolagemLateral } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";
import { cortinaSaiu, pedirNoTopo } from "./helpers/troca-loja";

// TROCA-LOJA-63: um formulário pertence à loja em que foi aberto. Com algo digitado, trocar de loja pergunta antes; e se outra aba
// trocou, o servidor recusa a gravação (409 «loja-mudou») sem gravar nada e a tela oferece voltar ou gravar na loja atual.

const URL_NOVO = "/financeiro/contas-a-pagar/novo";
const ROTA_PAGAR = "**/v1/financeiro/contas-a-pagar";

async function preparar(page: Page, request: APIRequestContext, info: TestInfo, prefixo: string) {
  const a = "Matriz Formulário";
  // nome comprido de propósito: os botões da pergunta não podem estourar a tela estreita
  const b = "Zona Sul Atacado e Varejo de Materiais de Construção";
  const api = await empresaPorApi(request, { prefixo, empresa: a, nome: "Admin Formulário" }, info);
  await api.post("/lojas", { nome: b });
  const lojas = (await api.get("/lojas")) as { id: string; nome: string }[];
  const lojaA = lojas.find((l) => l.nome !== b)!;
  const lojaB = lojas.find((l) => l.nome === b)!;
  // a conta bancária vale nas duas lojas: sem isto o sistema já recusaria gravar na outra, e o engano não apareceria
  const contas = (await api.get("/financeiro/contas-bancarias")) as { items: { id: string; nome: string }[] };
  for (const c of contas.items) await api.put(`/financeiro/contas-bancarias/${c.id}`, { nome: c.nome, loja_ids: [lojaA.id, lojaB.id] });
  await entrar(page, api.email, { aguardarSaida: true });
  return { api, a, b, lojaA, lojaB };
}

async function preencher(page: Page, descricao: string) {
  await page.getByLabel("Descrição do pagamento").fill(descricao);
  await page.getByTestId("lanc-valor").fill("150,00");
  await page.getByTestId("lanc-plano").selectOption({ label: "1.1.1 - Aluguel" });
}

/** A loja em que os lançamentos foram gravados, na ordem. */
function gravacoes(page: Page) {
  const lojas: string[] = [];
  page.on("response", (r) => {
    if (r.request().method() === "POST" && r.url().endsWith("/v1/financeiro/contas-a-pagar") && r.status() === 201)
      void r.json().then((j: { loja_id: string }) => lojas.push(j.loja_id)).catch(() => undefined); // melhor-esforço: a página pode navegar antes de o corpo chegar; a espera abaixo falha se nada entrar
  });
  return lojas;
}

/** Outra aba do mesmo navegador (mesmo cookie de sessão) troca de loja. */
async function trocarNaOutraAba(page: Page, nome: string) {
  const outra = await page.context().newPage();
  await outra.goto("/orcamentos");
  await pedirNoTopo(outra, nome);
  await cortinaSaiu(outra);
  await expect(outra.getByTestId("loja-atual").locator(".n")).toContainText(nome);
  await outra.close();
}

/** O access token desta aba vence na próxima chamada da rota: o cliente renova pelo cookie (já na outra loja) e a repete. */
async function vencerToken(page: Page, rotaVencida = ROTA_PAGAR, metodo = "POST") {
  let venceu = false;
  await page.route(rotaVencida, (rota) => {
    if (venceu || rota.request().method() !== metodo) return rota.fallback();
    venceu = true;
    return rota.fulfill(respostaProblema(401, "Unauthorized"));
  });
}

/** Os botões da pergunta cabem na tela e, no toque, têm o alvo de 44 px. */
async function perguntaCabe(page: Page, teste: string, toque: boolean) {
  const largura = page.viewportSize()!.width;
  for (const botao of await page.getByTestId(teste).getByRole("button").all()) {
    const caixa = (await botao.boundingBox())!;
    expect(caixa.x).toBeGreaterThanOrEqual(0);
    expect(caixa.x + caixa.width).toBeLessThanOrEqual(largura);
    if (toque) expect(caixa.height).toBeGreaterThanOrEqual(44);
    expect(await botao.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThanOrEqual(1);
  }
  await semRolagemLateral(page);
}

test("trocar de loja com o formulário preenchido: continuar, levar ou descartar", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const { a, b, lojaB } = await preparar(page, request, info, "lojaform");
  const gravadas = gravacoes(page);
  const atual = page.getByTestId("loja-atual").locator(".n");
  const pergunta = page.getByTestId("escolha-loja");
  const descricao = page.getByLabel("Descrição do pagamento");

  await page.goto(URL_NOVO);
  await expect(atual).toContainText(a);
  await preencher(page, "Aluguel digitado na matriz");
  await pedirNoTopo(page, b);
  await expect(pergunta).toContainText("ainda não salvou");
  await perguntaCabe(page, "escolha-loja", toque);
  await pergunta.getByRole("button", { name: /^Continuar na / }).click();
  await expect(pergunta).toHaveCount(0);
  await expect(page.getByTestId("cortina-troca")).toHaveCount(0);
  await expect(atual).toContainText(a);
  await expect(descricao).toHaveValue("Aluguel digitado na matriz");

  // Esc (ou o X) é «continuar»: nada troca
  await pedirNoTopo(page, b);
  await expect(pergunta).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(pergunta).toHaveCount(0);
  await expect(atual).toContainText(a);

  // levar: a tela vai para a outra loja com o que foi digitado, e é nela que grava
  await pedirNoTopo(page, b);
  await pergunta.getByRole("button", { name: /^Trocar e levar para a / }).click();
  await cortinaSaiu(page);
  await expect(atual).toContainText(b);
  await expect(descricao).toHaveValue("Aluguel digitado na matriz");
  await page.getByTestId("salvar-lancamento").click();
  await expect(page).toHaveURL(/\/financeiro\/contas-a-pagar\/[0-9a-f-]{36}$/);
  await expect.poll(() => gravadas).toEqual([lojaB.id]);

  // descartar: a tela nasce de novo na loja escolhida
  await page.goto(URL_NOVO);
  await expect(atual).toContainText(b);
  await preencher(page, "Rascunho para jogar fora");
  await pedirNoTopo(page, a);
  await pergunta.getByRole("button", { name: "Trocar e descartar" }).click();
  await cortinaSaiu(page);
  await expect(atual).toContainText(a);
  await expect(descricao).toHaveValue("");

  // sem nada digitado não há pergunta
  await pedirNoTopo(page, b);
  await cortinaSaiu(page);
  await expect(pergunta).toHaveCount(0);
  await expect(atual).toContainText(b);
});

test("outra aba trocou de loja: a gravação é recusada sem gravar e a tela oferece voltar ou gravar na atual", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const { a, b, lojaA, lojaB } = await preparar(page, request, info, "lojaaba");
  const gravadas = gravacoes(page);
  const janela = page.getByTestId("loja-mudou");
  const descricao = page.getByLabel("Descrição do pagamento");
  const salvar = page.getByTestId("salvar-lancamento");

  await page.goto(URL_NOVO);
  await preencher(page, "Conta aberta na matriz");
  await trocarNaOutraAba(page, b);
  await vencerToken(page);
  await salvar.click();
  await expect(janela).toContainText("Nada foi gravado");
  await expect(janela).toContainText(a);
  await expect(janela).toContainText(b);
  await perguntaCabe(page, "loja-mudou", toque);
  await janela.getByRole("button", { name: "Cancelar" }).click();
  await expect(janela).toHaveCount(0);
  await expect(descricao).toHaveValue("Conta aberta na matriz");
  expect(gravadas).toEqual([]);

  // voltar para a loja da tela e gravar lá
  await salvar.click();
  await janela.getByRole("button", { name: /^Voltar para a .+ e gravar$/ }).click();
  await expect(page).toHaveURL(/\/financeiro\/contas-a-pagar\/[0-9a-f-]{36}$/);
  await expect.poll(() => gravadas).toEqual([lojaA.id]);

  // gravar na loja atual, sabendo qual é
  await page.goto(URL_NOVO);
  await expect(page.getByTestId("loja-atual").locator(".n")).toContainText(a);
  await preencher(page, "Conta que vai para a zona sul");
  await trocarNaOutraAba(page, b);
  await vencerToken(page);
  await salvar.click();
  await janela.getByRole("button", { name: /^Gravar na / }).click();
  await expect(page).toHaveURL(/\/financeiro\/contas-a-pagar\/[0-9a-f-]{36}$/);
  await expect.poll(() => gravadas).toEqual([lojaA.id, lojaB.id]);
});

test("formulário sem nada digitado: a releitura do «quem sou eu» depois da troca em outra aba não muda a loja da tela", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { a, b, lojaA } = await preparar(page, request, info, "lojaparado");
  const atual = page.getByTestId("loja-atual").locator(".n");

  await page.clock.install();
  await page.goto(URL_NOVO);
  await preencher(page, "Conta já gravada na matriz");
  await page.getByTestId("salvar-lancamento").click();
  await expect(page).toHaveURL(/\/financeiro\/contas-a-pagar\/[0-9a-f-]{36}$/);
  const conta = new URL(page.url()).pathname;

  // o registro aberto para editar, sem tocar em nenhum campo
  await page.goto(`${conta}/editar`);
  await expect(page.getByLabel("Descrição do pagamento")).toHaveValue("Conta já gravada na matriz");
  await expect(atual).toContainText(a);
  await trocarNaOutraAba(page, b);

  // a rede volta: o token vence na releitura do registro (a renovação já traz a outra loja) e, passados os 5 min em que o «quem sou eu»
  // fica fresco, a volta seguinte o relê com o token novo. Um 401 no próprio /auth/me não serve: rota de entrada não renova.
  const redeVolta = () => page.evaluate(() => {
    window.dispatchEvent(new Event("offline"));
    window.dispatchEvent(new Event("online"));
  });
  await vencerToken(page, "**/v1/financeiro/contas-a-pagar/*", "GET");
  await page.clock.fastForward("00:30");
  const renovou = page.waitForResponse((r) => r.url().endsWith("/v1/auth/refresh") && r.ok());
  await redeVolta();
  await renovou;
  await page.clock.fastForward("06:00");
  await redeVolta();
  await expect(atual).toContainText(b);

  const recusada = page.waitForResponse((r) => r.request().method() === "PUT" && r.url().includes("/v1/financeiro/") && r.status() === 409);
  await page.getByTestId("salvar-lancamento").click();
  expect((await recusada).request().headers()["x-nitrous-loja"]).toBe(lojaA.id);
  await expect(page.getByTestId("loja-mudou")).toContainText("Nada foi gravado");
});
