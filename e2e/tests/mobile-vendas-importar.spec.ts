import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { fecharSemErros, vigiarErrosDaPagina } from "./helpers/erros-pagina";
import { verificaLayout } from "./helpers/layout";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { itemDoMenu } from "./helpers/pedido-celular";

// V-02b: importar orçamentos e vendas de planilha (Vendas → Importar planilha). Os documentos entram como histórico:
// marcados «importado», sem baixar estoque nem lançar no financeiro. Roda no desktop e nos perfis de toque (nome mobile-*).

const run = Date.now().toString(36);

test.describe.serial("Importar vendas de planilha", () => {
  let ctx: BrowserContext;
  let page: Page;
  let api: Awaited<ReturnType<typeof apiLogada>>;
  let erros: string[];
  let produto = "";
  let codigo = "";
  let toque = false;
  // alvos de 44 px só valem no toque; no computador o cabeçalho tem botões de 34 a 38 px (mesma regra dos demais specs)
  const layout = (opcoes: Parameters<typeof verificaLayout>[1] = {}) => verificaLayout(page, toque ? opcoes : { ...opcoes, minimo: 0 });

  test.beforeAll(async ({ browser }, info) => {
    toque = perfil(info).toque;
    ctx = await contextoDoPerfil(browser, info);
    page = await ctx.newPage();
    await page.clock.setFixedTime("2026-03-15T12:00:00-03:00"); // a lista abre no mês do navegador: as vendas importadas são de março de 2026 (QUAL-58)
    erros = vigiarErrosDaPagina(page).erros;
    const email = emailUnico("importar.pedidos", info);
    await cadastrarEmpresa(page, `Mercado Importa ${run}`, email, { nome: "Admin Importa" });
    api = await apiLogada(page.request, email);
  });
  test.afterAll(async () => ctx.close());

  test("prepara cliente e produto com estoque", async () => {
    const loja = (await api.get("/lojas"))[0].id as string;
    await api.post("/clientes", { tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", email: emailUnico("cliente.importa", test.info()) });
    produto = (await api.post("/produtos", { nome: "Arroz 5 kg", custo: "10,00", lojas: [{ loja_id: loja, atual: "8" }] })).id;
    codigo = (await api.get(`/produtos/${produto}`)).codigo as string;
  });

  test("importa pela lista de vendas e confere o histórico", async ({}, info) => {
    await page.goto("/vendas");
    // o botão fica à vista no cabeçalho (celular e tablet também), não escondido no menu de lote
    // no celular ele é um item de «Mais ações», sem passar pela seleção
    if (perfil(info).celular) await page.getByRole("button", { name: "Mais ações", exact: true }).click();
    await expect(itemDoMenu(page, info, "importar-pedidos", "Importar planilha")).toBeVisible();
    await layout();
    await itemDoMenu(page, info, "importar-pedidos", "Importar planilha").click();
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("Importar vendas");
    await layout({ formularios: true });

    const csv =
      "Número;Data;Nome do cliente;Código do produto;Quantidade;Valor unitário;Situação\n" +
      `3001;05/03/2026;Mercado Serra;${codigo};2;25,90;Concretizada\n` +
      `3002;06/03/2026;Cliente Que Não Existe;${codigo};1;25,90;Concretizada\n`;
    await page.getByTestId("arquivo-importacao").setInputFiles({ name: "vendas.csv", mimeType: "text/csv", buffer: Buffer.from(csv) });
    await expect(page.getByText("Vincule as colunas aos campos")).toBeVisible();
    await layout({ formularios: true });
    await page.getByTestId("conferir").click();
    await expect(page.getByText("1 prontas")).toBeVisible();
    await expect(page.getByText("Cliente não encontrado: Cliente Que Não Existe")).toBeVisible();
    await layout();
    const confirmacao = page.waitForResponse((r) => r.url().includes("/importacoes-pedidos/") && r.url().endsWith("/confirmar"));
    await page.getByTestId("confirmar-importacao").click();
    expect((await confirmacao).status()).toBe(200);
    await expect(page.getByRole("heading", { name: "1 importados" })).toBeVisible();

    // a venda existe, marcada «importado», e o estoque do produto continua em 8
    await page.goto("/vendas");
    await expect(page.locator("tbody, .lista-cartoes, main").first()).toContainText("3001");
    await expect(page.getByTestId("selo-importado").first()).toBeVisible(); // o selo aparece na própria lista
    await page.getByText("3001").first().click();
    await expect(page.getByTestId("selo-importado")).toBeVisible();
    expect(Number((await api.get(`/vendas/item/${produto}`)).estoque)).toBe(8);
    const lancs = await api.get("/financeiro/contas-a-receber");
    expect(JSON.stringify(lancs)).not.toContain("Comercial Serra");
  });

  test("o mapeamento da empresa volta na próxima planilha", async () => {
    await page.goto("/orcamentos/importar");
    const csv = "Número;Data;Nome do cliente;Código do produto;Quantidade;Valor unitário\n" + `3101;01/04/2026;Mercado Serra;${codigo};1;25,90\n`;
    await page.getByTestId("arquivo-importacao").setInputFiles({ name: "orcamentos.csv", mimeType: "text/csv", buffer: Buffer.from(csv) });
    await expect(page.getByText("Vincule as colunas aos campos")).toBeVisible();
    await expect(page.getByLabel("Campo para Número")).toHaveValue("numero");
    await page.getByTestId("conferir").click();
    await expect(page.getByText("1 prontas")).toBeVisible();
    // um segundo envio já abre com o mapeamento guardado
    await page.goto("/orcamentos/importar");
    await page.getByTestId("arquivo-importacao").setInputFiles({ name: "orcamentos2.csv", mimeType: "text/csv", buffer: Buffer.from(csv) });
    await expect(page.getByLabel("Campo para Quantidade")).toHaveValue("quantidade");
    await layout({ formularios: true });
    await fecharSemErros(page, erros);
  });
});
