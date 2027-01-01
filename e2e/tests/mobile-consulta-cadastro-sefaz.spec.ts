import { cadastrarConfirmado } from "./helpers/confirmacao-email";
import { expect, test } from "@playwright/test";
import { conferirAlturaDeToque, semRolagemLateral, emTodasAsLarguras } from "./helpers/layout";
import { emailUnico, SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { abrirParte, botaoSalvarCadastro } from "./helpers/cadastro";

test("consulta a inscrição estadual e aplica a sugestão só após confirmação", async ({ browser, viewport, isMobile, hasTouch }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const page = await browser.newPage({
    ...(process.env.E2E_PWA_URL ? { baseURL: process.env.E2E_PWA_URL } : {}),
    viewport: hasTouch ? viewport : { width: 1920, height: 1080 },
    isMobile,
    hasTouch,
  });
  try {
    const cadastro = await cadastrarConfirmado(page.request, "/v1/auth/cadastro", {
      data: {
        empresa: "Loja Consulta Cadastro", nome: "Admin Consulta Cadastro",
        email: emailUnico("cad-sefaz", info), senha: SENHA,
      },
    });
    expect(cadastro.status()).toBe(200);
    const { access_token } = await cadastro.json();
    const primeiroAcesso = await page.request.post("/v1/primeiro-acesso/encerrar", {
      headers: { Authorization: `Bearer ${access_token}` },
      data: { acao: "dispensar" },
    });
    expect(primeiroAcesso.status()).toBe(204);

    await page.goto("/cadastros/clientes/novo?completo=1", { waitUntil: "domcontentloaded" });
    await page.getByTestId("nome").fill("Cliente Consulta Cadastro");
    await page.getByTestId("documento").fill("12ABC34501DE35");
    const ie = page.getByRole("textbox", { name: /Inscrição estadual/ });
    await ie.fill("987654321");
    const indicador = page.getByLabel("Tipo de contribuinte");
    await indicador.selectOption("9");
    const uf = page.locator("#s-end .f").filter({ has: page.getByText("UF", { exact: true }) }).locator("select");
    await abrirParte(page, "Endereços"); // CEL-04: no celular o formulário é por partes
    await uf.selectOption("RJ");
    await abrirParte(page, "Dados gerais");

    const consultar = page.getByRole("button", { name: "Consultar na SEFAZ" });
    await consultar.click();
    await expect(page.locator(".consulta-cadastro-sefaz").getByRole("alert")).toContainText("Consulta indisponível na UF RJ neste ambiente.");
    await abrirParte(page, "Endereços");
    await uf.selectOption("BA");
    await abrirParte(page, "Dados gerais");
    await consultar.click();

    const resultado = page.getByRole("region", { name: "Resultado da consulta SEFAZ" });
    await expect(resultado).toContainText("Consulta simulada");
    await expect(resultado).toContainText("IE 123456789 · Habilitado");
    await expect(ie).toHaveValue("987654321");
    await expect(indicador).toHaveValue("9");
    const aplicar = resultado.getByRole("button", { name: "Aplicar sugestão" });
    const campo = page.locator(".consulta-cadastro-sefaz-campo");
    const larguras = hasTouch ? [viewport!.width] : [1920, 1366];
    await emTodasAsLarguras(page, async ({ width, tema }) => {
      await semRolagemLateral(page, { referencia: "janela", repetir: true });
      conferirAlturaDeToque((await consultar.boundingBox())?.height ?? 0);
      conferirAlturaDeToque((await aplicar.boundingBox())?.height ?? 0);
      if (hasTouch) expect(parseFloat(await ie.evaluate((el) => getComputedStyle(el).fontSize))).toBeGreaterThanOrEqual(16);
      const limiteCampo = (await campo.boundingBox())!;
      const isento = (await campo.locator(".ck").boundingBox())!;
      expect(isento.x + isento.width).toBeLessThanOrEqual(limiteCampo.x + limiteCampo.width + 1);
      await campo.screenshot({ path: info.outputPath(`consulta-${width}-${tema}.png`) });
    }, { larguras, altura: 1080, redimensionar: !hasTouch });

    await aplicar.click();
    await expect(ie).toHaveValue("123456789");
    await expect(indicador).toHaveValue("1");
    await botaoSalvarCadastro(page).click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Cliente Consulta Cadastro");
  } finally {
    await page.close();
  }
});
