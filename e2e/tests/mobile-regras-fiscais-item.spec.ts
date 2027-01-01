import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { conferirAlturaDeToque, semRolagemLateral, verificaNaTela } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { abrirParteDoItem } from "./helpers/cadastro";

// fiscal-54: as regras fiscais do grupo e do produto escolhem o grupo de tributação e a natureza entre os cadastrados; o texto livre
// antigo que não existe continua no campo, marcado.

test("escolhe grupo de tributação e natureza nas regras do grupo de produtos e do produto", async ({ browser, isMobile, hasTouch }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const ctx = await contextoDoPerfil(browser, info, { viewportPadrao: { width: 1366, height: 850 } });
  const page = await ctx.newPage();
  try {
    const empresaApi = await empresaPorApi(page.request, { prefixo: "regras.item", empresa: "Regras Fiscais E2E", nome: "Dono Regras", base, verificarGet: true }, info);
    const [lojas, unidades] = await Promise.all([empresaApi.get("/lojas"), empresaApi.get("/unidades")]);
    const grupo = await empresaApi.post("/grupos-produtos", { nome: "Mercearia", regras_fiscais: [{ grupo_tributacao: "Nome digitado antigo" }] });
    const produto = await empresaApi.post("/produtos", { nome: "Arroz regra", grupo_id: grupo.id, unidade_id: unidades[0].id, custo: "10", lojas: [{ loja_id: lojas[0].id, atual: "5" }] });

    const conferirCampos = async (campos: import("@playwright/test").Locator[]) => {
      for (const campo of campos) {
        await verificaNaTela(campo, "campo da regra fiscal");
        if (isMobile || hasTouch) {
          const medidas = await campo.evaluate((el) => ({ altura: el.getBoundingClientRect().height, fonte: parseFloat(getComputedStyle(el).fontSize) }));
          conferirAlturaDeToque(medidas.altura);
          expect(medidas.fonte).toBeGreaterThanOrEqual(16);
        }
      }
      await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });
    };

    // Grupo de produtos: o valor antigo aparece marcado e é trocado por um grupo existente, com a natureza.
    await page.goto("/itens/auxiliares?aba=grupos");
    await page.getByRole("button", { name: "Editar Mercearia" }).click();
    const dialogo = page.getByRole("dialog", { name: "Editar grupo" });
    const grupoTrib = dialogo.getByLabel("Grupo de tributação", { exact: true });
    const natureza = dialogo.getByLabel("Natureza de operação", { exact: true });
    await expect(grupoTrib.locator("option:checked")).toHaveText("Nome digitado antigo (não cadastrado)");
    await expect(dialogo.getByText("Este grupo não existe: os impostos seguem a natureza de operação.")).toBeVisible();
    await conferirCampos([grupoTrib, natureza]);
    await grupoTrib.selectOption({ label: "Venda balcão" });
    await natureza.selectOption({ label: "Venda balcão" });
    await expect(dialogo.getByText("Este grupo não existe: os impostos seguem a natureza de operação.")).toHaveCount(0);
    await dialogo.getByRole("button", { name: "Salvar grupo" }).click();
    await expect(dialogo).toHaveCount(0);
    const grupos = await empresaApi.get("/grupos-produtos");
    expect(grupos[0].regras_fiscais).toEqual([{ grupo_tributacao: "Venda balcão", natureza: "Venda balcão" }]);

    // Produto: regra nova, só com opções dos cadastros; «Todas» grava sem natureza.
    await page.goto(`/itens/produtos/${produto.id}/editar`);
    await abrirParteDoItem(page, "Impostos"); // CEL-09B: no celular o cadastro é em partes
  await expect(page.getByText("Usa a regra do grupo Mercearia.")).toBeVisible();
    await page.getByRole("button", { name: "Adicionar regra fiscal" }).click();
    const tabela = page.getByRole("table", { name: "Regras fiscais do produto" });
    const grupoItem = tabela.getByLabel("Grupo de tributação", { exact: true });
    const naturezaItem = tabela.getByLabel("Natureza de operação", { exact: true });
    await grupoItem.selectOption({ label: "Venda de mercadoria" });
    await expect(naturezaItem.locator("option:checked")).toHaveText("Todas");
    await conferirCampos([grupoItem, naturezaItem]);
    const salvo = page.waitForResponse((res) => new URL(res.url()).pathname === `/v1/produtos/${produto.id}` && res.request().method() === "PUT");
    await page.getByRole("button", { name: /Salvar produto/ }).click();
    const resposta = await salvo;
    expect(resposta.status(), await resposta.text()).toBe(200);
    expect((await empresaApi.get(`/produtos/${produto.id}`)).regras_fiscais).toEqual([{ grupo_tributacao: "Venda de mercadoria" }]);
  } finally {
    await ctx.close();
  }
});
