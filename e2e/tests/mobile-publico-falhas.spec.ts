import { test, expect, type Page } from "@playwright/test";
import { criarPedidoPublico } from "./helpers/pedido-publico";
import { falharLista, respostaProblema } from "./helpers/falhar-rota";
import { conferirAlturaDeToque, semRolagemLateral, verificaNaTela } from "./helpers/layout";
import { perfil } from "./helpers/perfil";

// DUP-89: o link público do pedido e o do DANFE só dizem «Link não encontrado» no 404 (e no token cortado, que a API recusa com 422). O 410 mostra o cartão do link expirado e
// qualquer outra falha (500, rede) mostra «Não foi possível carregar…» com «Tentar de novo», que recarrega. Computador e os perfis
// de toque (a regra vem de `perfil(info)`, nunca do nome do perfil).
const TOKEN_FALSO = "AAAAAAAAAAAAAAAAAAAAAA";

/** Erro com «Tentar de novo»: visível, na tela e, no toque, com alvo de 44 px. */
async function confereErro(page: Page, oque: string, motivo: string | RegExp, toque: boolean) {
  const erro = page.getByRole("alert").filter({ hasText: `Não foi possível carregar ${oque}` });
  await expect(erro).toBeVisible();
  await expect(erro).toContainText(motivo);
  await expect(page.getByText("Link não encontrado")).toHaveCount(0);
  await verificaNaTela(erro, `erro de ${oque}`);
  const tentar = erro.getByRole("button", { name: "Tentar de novo" });
  if (toque) conferirAlturaDeToque((await tentar.boundingBox())?.height ?? 0);
  await semRolagemLateral(page);
  return { erro, tentar };
}

/** Responde 410 (sem `detail`, como o apperr) nas leituras do caminho; devolve a função que desfaz. */
async function expirado(page: Page, caminho: RegExp) {
  await page.route(caminho, (route) =>
    route.request().method() === "GET"
      ? route.fulfill(respostaProblema(410, "Gone", { type: null, detail: null }))
      : route.continue(),
  );
  return () => page.unroute(caminho);
}

async function confereExpirado(page: Page) {
  await expect(page.getByRole("heading", { name: "Link expirado" })).toBeVisible();
  await expect(page.getByText("Este link expirou. Peça um novo a quem enviou.")).toBeVisible();
  await expect(page.getByRole("button", { name: "Tentar de novo" })).toHaveCount(0);
  await semRolagemLateral(page);
}

test("pedido público: 500 mostra «Tentar de novo» e recupera; 410 mostra o link expirado; 404 e token cortado seguem «Link não encontrado»", async ({ browser }, info) => {
  const { toque } = perfil(info);
  const page = await browser.newPage();
  try {
    const { pedido } = await criarPedidoPublico(page.request, "Link Publico E2E", `dup89.${info.project.name}.${Date.now()}@nitrous.test`, { valorPrincipal: "100.00", nomes: { cliente: "Cliente Link", produto: "Produto do Link" } });
    const api = new RegExp(`/v1/publico/pedidos/${pedido.token}$`);

    await test.step("500: erro com «Tentar de novo», que carrega o documento", async () => {
      const f = await falharLista(page, api, 1);
      await page.goto(`/p/${pedido.token}`);
      const { erro, tentar } = await confereErro(page, "o documento", "Falha simulada", toque);
      await tentar.click();
      await expect(page.getByText("Produto do Link")).toBeVisible();
      await expect(erro).toHaveCount(0);
      expect(f.falhas()).toBe(1);
      await f.parar();
    });

    await test.step("sem rede: erro com «Tentar de novo», não «Link não encontrado»", async () => {
      const f = await falharLista(page, api, 1, "rede");
      await page.reload();
      const { tentar } = await confereErro(page, "o documento", "Sem conexão", toque);
      await tentar.click();
      await expect(page.getByText("Produto do Link")).toBeVisible();
      await f.parar();
    });

    await test.step("410: cartão do link expirado, sem «Tentar de novo»", async () => {
      const desfaz = await expirado(page, api);
      await page.reload();
      await confereExpirado(page);
      await desfaz();
    });

    await test.step("404: o cartão de sempre", async () => {
      await page.goto(`/p/${TOKEN_FALSO}`);
      await expect(page.getByRole("heading", { name: "Link não encontrado" })).toBeVisible();
      await expect(page.getByText("Este documento não existe mais ou o link está incompleto. Fale com quem enviou.")).toBeVisible();
      await expect(page.getByRole("button", { name: "Tentar de novo" })).toHaveCount(0);
    });

    await test.step("token cortado (a API recusa pelo tamanho): «Link não encontrado», sem «Tentar de novo»", async () => {
      await page.goto(`/p/${pedido.token.slice(0, 4)}`);
      await expect(page.getByRole("heading", { name: "Link não encontrado" })).toBeVisible();
      await expect(page.getByRole("button", { name: "Tentar de novo" })).toHaveCount(0);
    });
  } finally {
    await page.close();
  }
});

test("DANFE público: 500 mostra «Tentar de novo» e recupera; 410 mostra o link expirado; 404 e token cortado seguem «Link não encontrado»", async ({ browser }, info) => {
  const { toque } = perfil(info);
  const page = await browser.newPage();
  try {
    const api = new RegExp(`/v1/publico/notas/${TOKEN_FALSO}/danfe$`);
    const naoEncontrada = page.getByText("Esta nota não existe mais, ainda não foi emitida ou o link está incompleto. Fale com quem enviou.");

    await test.step("500: erro com «Tentar de novo»; a nova leitura chega à API (404 do token falso)", async () => {
      const f = await falharLista(page, api, 1);
      await page.goto(`/nfe/danfe/${TOKEN_FALSO}`);
      const { erro, tentar } = await confereErro(page, "a nota", "Falha simulada", toque);
      await expect(naoEncontrada).toHaveCount(0);
      await tentar.click();
      await expect(page.getByRole("heading", { name: "Link não encontrado" })).toBeVisible();
      await expect(naoEncontrada).toBeVisible();
      await expect(erro).toHaveCount(0);
      expect(f.falhas()).toBe(1);
      await f.parar();
    });

    await test.step("sem rede: erro com «Tentar de novo»", async () => {
      const f = await falharLista(page, api, 1, "rede");
      await page.reload();
      await confereErro(page, "a nota", "Sem conexão", toque);
      await f.parar();
    });

    await test.step("410: cartão do link expirado, sem «Tentar de novo»", async () => {
      const desfaz = await expirado(page, api);
      await page.reload();
      await confereExpirado(page);
      await expect(naoEncontrada).toHaveCount(0);
      await desfaz();
    });

    await test.step("token cortado (a API recusa pelo tamanho): «Link não encontrado», sem «Tentar de novo»", async () => {
      await page.goto("/nfe/danfe/AAAA");
      await expect(page.getByRole("heading", { name: "Link não encontrado" })).toBeVisible();
      await expect(naoEncontrada).toBeVisible();
      await expect(page.getByRole("button", { name: "Tentar de novo" })).toHaveCount(0);
    });
  } finally {
    await page.close();
  }
});

// DUP-89b: o portal do cliente segue o mesmo critério. O portal não responde 410 (o link vencido ou revogado vira o 404 de sempre):
// o 404 mostra «Página não encontrada»; 500 e rede mostram «Tentar de novo», que recarrega.
test("portal do cliente: 500 e rede mostram «Tentar de novo» e recuperam; 404 segue «Página não encontrada»", async ({ browser }, info) => {
  const { toque } = perfil(info);
  const page = await browser.newPage();
  try {
    const api = new RegExp(`/v1/publico/portal/${TOKEN_FALSO}$`);
    const naoEncontrada = page.getByTestId("portal-404");

    await test.step("500: erro com «Tentar de novo»; a nova leitura chega à API (404 do token falso)", async () => {
      const f = await falharLista(page, api, 1);
      await page.goto(`/portal/${TOKEN_FALSO}`);
      const { erro, tentar } = await confereErro(page, "o portal", "Falha simulada", toque);
      await expect(naoEncontrada).toHaveCount(0);
      await tentar.click();
      await expect(naoEncontrada).toContainText("Página não encontrada");
      await expect(erro).toHaveCount(0);
      expect(f.falhas()).toBe(1);
      await f.parar();
    });

    await test.step("sem rede: erro com «Tentar de novo», não «Página não encontrada»", async () => {
      const f = await falharLista(page, api, 1, "rede");
      await page.reload();
      const { tentar } = await confereErro(page, "o portal", "Sem conexão", toque);
      await tentar.click();
      await expect(naoEncontrada).toContainText("Página não encontrada");
      await f.parar();
    });

    await test.step("404: a página de sempre, sem «Tentar de novo»", async () => {
      await page.goto(`/portal/${TOKEN_FALSO}`);
      await expect(naoEncontrada).toContainText("Página não encontrada");
      await expect(page.getByRole("button", { name: "Tentar de novo" })).toHaveCount(0);
      await semRolagemLateral(page);
    });
  } finally {
    await page.close();
  }
});
