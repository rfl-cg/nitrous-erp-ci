import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test, type Page } from "@playwright/test";
import { usarServidorDeDesenvolvimento } from "./helpers/ambiente";
import { simularAreaDeTransferencia } from "./helpers/area-de-transferencia";
import { abrirContaNoToque, botaoDoMenu, ehCelular } from "./helpers/navegacao";

function observar(page: Page, baseURL: string) {
  const origem = new URL(baseURL);
  return page.route("**/v1/publico/observabilidade", (route) => route.fulfill({
    json: { dsn: `${origem.protocol}//chave@${origem.host}/4`, environment: "test", release: "e2e", traces_sample_rate: 0, replays_on_error_sample_rate: 0 },
  }));
}

async function cadastrar(page: Page) {
  const { email } = await empresaPorApi(page.request, { prefixo: "relato", empresa: "Empresa Relato E2E", nome: "Operador Relato E2E", senha: "Senha Forte@12345" }, test.info());
  return email;
}

test.describe("dev", () => {
  usarServidorDeDesenvolvimento(test); // I-19: importa /src/... (só no Vite dev)
test("envia pelo menu e vincula um relato ao erro da rota", async ({ browser, baseURL, viewport, isMobile, hasTouch }) => {
  const page = await browser.newPage({ baseURL, viewport, isMobile, hasTouch });
  try {
    const email = await cadastrar(page);
    await observar(page, baseURL!);
    const area = await simularAreaDeTransferencia(page, "ok");
    const eventos: string[] = [];
    let falhar = true;
    await page.route("**/api/4/envelope/**", async (route) => {
      const corpo = route.request().postDataBuffer()!.toString("utf8");
      if (falhar && corpo.includes("Relato de teste pelo menu")) {
        falhar = false;
        await route.fulfill({ status: 503, body: "{}" });
        return;
      }
      eventos.push(corpo);
      await route.fulfill({ body: "{}" });
    });
    await page.route(/\/src\/pages\/cadastros\/PessoasLista\.tsx(?:\?|$)/, (route) => route.fulfill({
      contentType: "text/javascript",
      body: 'export function PessoasLista() { throw new Error("Falha forçada da rota"); }',
    }));

    await page.goto("/");
    const toque = isMobile || !!hasTouch || (viewport?.width ?? 1280) < 768;
    if (toque) await abrirContaNoToque(page);
    else await page.getByTestId("menu-conta").click();
    await page.getByRole("button", { name: "Reportar problema" }).click();
    const dialogo = page.getByRole("dialog", { name: "Reportar problema" });
    await dialogo.getByRole("button", { name: "Enviar", exact: true }).click();
    await expect(dialogo.getByText("Escreva o que aconteceu para enviar.")).toBeVisible();
    await expect(dialogo.getByRole("checkbox", { name: /Incluir uma captura/ })).toBeChecked();
    const descricao = dialogo.getByRole("textbox", { name: /O que aconteceu/ });
    await descricao.fill("Relato de teste pelo menu");
    if (toque) await dialogo.getByRole("button", { name: "Enviar", exact: true }).click();
    else await descricao.press("Control+Enter");
    await expect(dialogo.getByText("Não foi possível enviar agora.")).toBeVisible();
    await expect(descricao).toHaveValue("Relato de teste pelo menu");
    await dialogo.getByRole("button", { name: "Tentar de novo" }).click();
    await expect(dialogo.getByText("Recebemos o seu relato")).toBeVisible();
    await expect(dialogo.getByText(/^R-[\dA-F]{6}$/)).toBeVisible();
    const feedback = eventos.find((evento) => evento.includes("Relato de teste pelo menu"))!;
    expect(feedback).toContain('"filename":"captura-mascarada.png"');
    expect(feedback).toContain('"tenant_id"');
    expect(feedback).not.toContain(email);
    await dialogo.getByRole("button", { name: "Fechar", exact: true }).last().click();

    await page.keyboard.press("Control+k");
    await page.getByRole("textbox", { name: "Busca global" }).fill("Reportar problema");
    await page.getByRole("dialog", { name: "Paleta de comandos" }).getByText("Reportar problema", { exact: true }).click();
    await expect(dialogo).toBeVisible();
    await dialogo.getByRole("button", { name: "Cancelar" }).click();

    await page.keyboard.press("Control+k");
    await page.getByRole("textbox", { name: "Busca global" }).fill("Clientes");
    await page.getByRole("dialog", { name: "Paleta de comandos" }).getByText("Clientes", { exact: true }).click();
    await expect(page).toHaveURL(/\/cadastros\/clientes$/);
    await expect(page.getByRole("heading", { name: "Esta tela encontrou um erro" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Recarregar a tela" })).toBeVisible();
    await expect(page.getByRole("link", { name: "Voltar ao início" })).toBeVisible();
    await expect(toque ? botaoDoMenu(page) : page.getByTestId("menu-conta")).toBeVisible();
    // OBS-08: a tela de erro traz o código do erro com «Copiar» (o mesmo componente das listas)
    const codigoDoErro = page.getByTestId("codigo-erro");
    await expect(codigoDoErro).toContainText("Código do erro");
    const valorDoCodigo = (await codigoDoErro.getByTestId("codigo-erro-valor").textContent())!.trim();
    await codigoDoErro.getByRole("button", { name: /Copiar/ }).click();
    await expect(codigoDoErro.getByRole("status")).toHaveText("Código copiado.");
    expect(await area.copiados()).toEqual([valorDoCodigo]);
    await page.getByRole("button", { name: "Contar o que aconteceu" }).click();
    await expect(dialogo.getByText(/Ligado ao erro/)).toBeVisible();
    await descricao.fill("Relato vinculado à falha de teste");
    await dialogo.getByRole("checkbox", { name: /Incluir uma captura/ }).uncheck();
    await dialogo.getByRole("button", { name: "Enviar", exact: true }).click();
    await expect(dialogo.getByText("Recebemos o seu relato")).toBeVisible();
    const erro = eventos.find((evento) => evento.includes('"type":"event"'))!;
    const erroId = JSON.parse(erro.split("\n")[0]).event_id;
    const vinculado = eventos.find((evento) => evento.includes("Relato vinculado à falha de teste"))!;
    expect(vinculado).toContain(`"associated_event_id":"${erroId}"`);
    expect(vinculado).not.toContain("captura-mascarada.png");
  } finally {
    await page.close();
  }
});
});

test("oculta a entrada do relato sem DSN", async ({ browser, baseURL, viewport, isMobile, hasTouch }) => {
  const page = await browser.newPage({ baseURL, viewport, isMobile, hasTouch });
  try {
    await cadastrar(page);
    await page.route("**/v1/publico/observabilidade", (route) => route.fulfill({ json: { dsn: "" } }));
    const config = page.waitForResponse("**/v1/publico/observabilidade");
    await page.goto("/");
    await config;
    const toque = isMobile || !!hasTouch || (viewport?.width ?? 1280) < 768;
    if (toque) await abrirContaNoToque(page);
    else await page.getByTestId("menu-conta").click();
    await expect(page.getByRole("button", { name: "Reportar problema" })).toHaveCount(0);
    await page.keyboard.press("Control+k");
    await page.getByRole("textbox", { name: "Busca global" }).fill("Reportar problema");
    const paleta = page.getByRole("dialog", { name: "Paleta de comandos" });
    await expect(paleta).toBeVisible();
    await expect(paleta.getByText("Reportar problema", { exact: true })).toHaveCount(0);
  } finally {
    await page.close();
  }
});

const PWA = process.env.E2E_PWA_URL;
const chunkRelato = /\/assets\/ReportarProblema-[^/]+\.js$/;

for (const falharChunk of [false, true]) {
  test(falharChunk ? "preserva a casca se o formulário não carregar offline" : "abre e guarda o relato offline antes do primeiro uso", async ({ browser, viewport, isMobile, hasTouch }) => {
    test.skip(!PWA, "defina E2E_PWA_URL (build de produção servido por vite preview)");
    const page = await browser.newPage({ baseURL: PWA, viewport, isMobile, hasTouch, serviceWorkers: "block" });
    let liberarChunk = () => {};
    try {
      await cadastrar(page);
      await observar(page, PWA!);
      let chunkSolicitado: Promise<unknown>;
      if (falharChunk) {
        const aguardarOffline = new Promise<void>((resolve) => { liberarChunk = resolve; });
        await page.route(chunkRelato, async (route) => {
          await aguardarOffline;
          await route.abort("internetdisconnected");
        });
        chunkSolicitado = page.waitForRequest(chunkRelato);
      } else {
        chunkSolicitado = page.waitForResponse((res) => chunkRelato.test(res.url()) && res.ok());
      }
      await page.goto("/", { waitUntil: "domcontentloaded" });
      await chunkSolicitado;
      const busca = page.getByTestId("busca-global");
      await busca.click();
      const paleta = page.getByRole("dialog", { name: "Paleta de comandos" });
      await paleta.getByRole("textbox", { name: "Busca global" }).fill("Reportar problema");
      const acao = paleta.getByText("Reportar problema", { exact: true });
      await expect(acao).toBeVisible();

      // A identidade da janela permite detectar inclusive uma recarga para a mesma URL.
      await page.evaluate(() => document.body.dataset.antesOffline = "presente");
      await page.context().setOffline(true);
      await acao.click();
      liberarChunk();
      if (falharChunk) {
        await expect(page.getByRole("alert").filter({ hasText: "Não foi possível abrir o formulário de relato." })).toBeVisible();
        await page.getByRole("button", { name: "Fechar aviso" }).click();
      } else {
        const dialogo = page.getByRole("dialog", { name: "Reportar problema" });
        await dialogo.getByRole("textbox", { name: /O que aconteceu/ }).fill("Relato aberto sem internet");
        await dialogo.getByRole("button", { name: "Guardar e enviar depois" }).click();
        await expect(dialogo.getByText("Relato guardado neste aparelho")).toBeVisible();
        expect(await page.evaluate(() => localStorage.getItem("nitrous:relatos-pendentes"))).toContain("Relato aberto sem internet");
        await dialogo.getByRole("button", { name: "Fechar", exact: true }).last().click();
      }
      await expect(busca).toBeVisible();
      await expect(page.locator("body")).toHaveAttribute("data-antes-offline", "presente");
    } finally {
      liberarChunk();
      await page.close();
    }
  });
}

test("trata a falha de carregamento de uma rota do modo vendedor sem recarregar offline", async ({ browser, viewport, isMobile, hasTouch }) => {
  test.skip(!PWA, "defina E2E_PWA_URL (build de produção servido por vite preview)");
  const page = await browser.newPage({ baseURL: PWA, viewport, isMobile, hasTouch, serviceWorkers: "block" });
  try {
    await cadastrar(page);
    await page.goto("/campo");
    // no celular o dono chega aos pedidos pelo «Menu» (CEL-01), aberto ainda com sinal
    const noCelular = await ehCelular(page);
    if (noCelular) await botaoDoMenu(page).tap();
    const pedidos = noCelular ? page.getByTestId("campo-pedidos") : page.getByRole("navigation", { name: "Modo vendedor" }).getByRole("link", { name: "Pedidos" });
    await expect(pedidos).toBeVisible();
    await page.evaluate(() => document.body.dataset.antesOffline = "presente");
    await page.context().setOffline(true);
    await pedidos.click();
    await expect(page).toHaveURL(/\/campo\/rascunhos$/);
    await expect(page.getByText("Something went wrong!")).toBeVisible();
    await expect(page.getByText("Esta tela encontrou um erro")).toHaveCount(0);
    await expect(page.locator("body")).toHaveAttribute("data-antes-offline", "presente");
  } finally {
    await page.close();
  }
});
