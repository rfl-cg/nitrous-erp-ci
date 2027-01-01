import { esperarFechamentoDasFolhas } from "./helpers/esperas";
import { expect, test } from "@playwright/test";
import { passoDoAssistente } from "./helpers/campos";
import { conferirAlturaDeToque, semRolagemLateral, emTodasAsLarguras } from "./helpers/layout";
import { cadastrarEmpresa } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

test("configura o QR Code da NFC-e por ambiente e confirma alterações de Produção", async ({ browser, isMobile, hasTouch }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const page = await browser.newPage(info.project.use);
  try {
    await cadastrarEmpresa(page, "Fiscal QR Code", `fiscal-qr.${crypto.randomUUID()}@nitrous.test`, { nome: "Admin fiscal" });
    await page.goto("/fiscal/auxiliares?aba=configuracoes");

    const bloco = page.getByRole("region", { name: "QR Code do cupom" });
    const hom = bloco.getByRole("combobox", { name: "QR Code em Homologação" });
    const prod = bloco.getByRole("combobox", { name: "QR Code em Produção" });
    const salvar = page.getByTestId("salvar-config-fiscal");
    const dialogo = page.getByRole("dialog");
    const ajuda = bloco.getByText("Orientação sobre a versão", { exact: true });
    const csc = page.getByLabel("CSC de Homologação", { exact: true });
    const apagar = page.getByRole("button", { name: "Excluir o CSC de Homologação", exact: true });
    const aguardarSalvamento = () => page.waitForResponse((res) =>
      new URL(res.url()).pathname === "/v1/fiscal/config" && res.request().method() === "PUT" && res.ok());
    const confirmarTroca = async (versao: "2" | "3") => {
      await salvar.click();
      await expect(dialogo).toContainText(`Alterar o QR Code da Produção para a versão ${versao}?`);
      const gravado = aguardarSalvamento();
      await dialogo.getByRole("button", { name: `Alterar para a versão ${versao}` }).click();
      await gravado;
      await expect(prod).toHaveValue(versao);
    };

    await expect(hom).toHaveValue("2");
    await expect(prod).toHaveValue("2");
    await expect(hom.locator("xpath=ancestor::label")).toContainText("em uso");
    await ajuda.click();
    await expect(bloco.getByText("As duas versões")).toBeVisible();
    const toque = isMobile || hasTouch;
    await emTodasAsLarguras(page, async () => {
      const [h, p] = await Promise.all([hom.boundingBox(), prod.boundingBox()]);
      expect(h && p).toBeTruthy();
      expect(toque ? p!.y > h!.y : p!.x > h!.x).toBeTruthy();
      await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });
      if (toque) {
        conferirAlturaDeToque(h!.height);
        expect(await hom.evaluate((el) => parseFloat(getComputedStyle(el).fontSize))).toBeGreaterThanOrEqual(16);
        conferirAlturaDeToque((await ajuda.boundingBox())!.height);
      }
    }, { larguras: toque ? [page.viewportSize()!.width] : [1366, 1920], altura: "atual" });

    const ambiente = page.getByLabel("Ambiente da NFC-e");
    await csc.fill("12345678901234567890123456789012");
    await page.getByLabel("ID do token de Homologação", { exact: true }).fill("000011");
    await ambiente.selectOption("1");
    await salvar.click();
    await expect(page.getByText("A versão 2 do QR Code usa o CSC. Informe o CSC antes de alterar a versão.")).toBeVisible();
    await expect(dialogo).toBeHidden();
    await ambiente.selectOption("2");

    await prod.selectOption("3");
    await expect(bloco.getByText(/A Homologação ainda está na versão 2/)).toBeVisible();
    await salvar.click();
    await expect(dialogo).toContainText("Alterar o QR Code da Produção para a versão 3?");
    await dialogo.getByRole("button", { name: "Cancelar" }).click();
    await esperarFechamentoDasFolhas(page);
    await page.reload();
    await expect(prod).toHaveValue("2");

    await hom.selectOption("3");
    await prod.selectOption("3");
    await csc.fill("12345678901234567890123456789012");
    await page.getByLabel("CSC de Produção", { exact: true }).fill("98765432109876543210987654321098");
    await page.getByLabel("ID do token de Homologação", { exact: true }).fill("000011");
    await page.getByLabel("ID do token de Produção", { exact: true }).fill("000021");
    await expect(csc.locator("xpath=ancestor::label")).toContainText("opcional na versão 3");
    await confirmarTroca("3");
    await expect(apagar).toBeVisible();

    await hom.selectOption("2");
    await apagar.click();
    await expect(page.getByText(/Altere a Homologação para a versão 3 antes de excluir/)).toBeVisible();
    await hom.selectOption("3");
    await apagar.click();
    await expect(dialogo).toContainText("Excluir o CSC de Homologação?");
    const apagado = aguardarSalvamento();
    await dialogo.getByRole("button", { name: "Excluir CSC", exact: true }).click();
    await apagado;
    await expect(apagar).toBeHidden();
    await expect(page.getByRole("button", { name: "Excluir o CSC de Produção", exact: true })).toBeVisible();
    await expect(page.getByLabel("ID do token de Homologação", { exact: true })).toHaveValue("000011");
    await expect(page.getByLabel("ID do token de Produção", { exact: true })).toHaveValue("000021");

    await hom.selectOption("2");
    await prod.selectOption("2");
    await salvar.click();
    await expect(page.getByText("A versão 2 do QR Code usa o CSC. Informe o CSC antes de alterar a versão.")).toBeVisible();
    await expect(dialogo).toBeHidden();
    await hom.selectOption("3");
    await confirmarTroca("2");
    const apagarProducao = page.getByRole("button", { name: "Excluir o CSC de Produção", exact: true });
    await apagarProducao.click();
    await expect(page.getByText(/Altere a Produção para a versão 3 antes de excluir/)).toBeVisible();
    await expect(dialogo).toBeHidden();

    await page.getByTestId("config-fiscal-etapas").click();
    const etapa = passoDoAssistente(page);
    for (let i = 0; i < 4; i++) {
      if ((await etapa.textContent())?.includes("NFC-e")) break;
      await page.getByTestId("assistente-proximo").click();
    }
    await expect(etapa).toContainText("NFC-e");
    await expect(hom).toHaveValue("3");
    await expect(prod).toHaveValue("2");
    await page.getByTestId("assistente-proximo").click();
    await page.getByRole("button", { name: "Configurar depois", exact: true }).click();
    await page.getByRole("button", { name: "Pular", exact: true }).click();
    const resumo = page.getByTestId("revisao-nfce");
    await expect(resumo).toContainText("QR Code em Homologação");
    await expect(resumo).toContainText("QR Code em Produção");

    await page.route("**/v1/fiscal/config*", async (route) => {
      const resposta = await route.fetch();
      await route.fulfill({ response: resposta, json: { ...await resposta.json(), qr_versao_travada: 3 } });
    });
    await page.goto("/fiscal/auxiliares?aba=configuracoes");
    await expect(hom).toBeDisabled();
    await expect(prod).toBeDisabled();
    await expect(prod).toHaveValue("2");
    await expect(bloco.getByText("Versão fixada pelo suporte.")).toBeVisible();
    await expect(bloco.getByText(/independentemente da seleção abaixo/)).toBeVisible();
    await apagarProducao.click();
    await expect(page.getByText(/Altere a Produção para a versão 3 antes de excluir/)).toBeVisible();
    await expect(dialogo).toBeHidden();
  } finally {
    await page.close();
  }
});
