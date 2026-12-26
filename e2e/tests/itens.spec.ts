import { expect, test, type Page } from "@playwright/test";
import { cadastrarEmpresa } from "./helpers/empresa";
import { abrirPaginaVigiada } from "./helpers/erros-pagina";
import { sairDaConta } from "./helpers/navegacao";

// Etapa 1 — Itens (produtos, serviços, auxiliares e etiquetas) de ponta a ponta no navegador.

const run = Date.now().toString(36);

test.describe.serial("Itens", () => {
  let page: Page;
  let erros: string[];
  test.beforeAll(async ({ browser }) => {
    ({ page, erros } = await abrirPaginaVigiada(browser));
  });
  test.afterAll(async () => page.close());

  test("dock abre o submenu de Cadastros com os produtos", async () => {
    await cadastrarEmpresa(page, `Mercado Itens ${run}`, `itens.${run}@nitrous.test`);
    // MENU-62: o módulo «Itens» virou os grupos de produtos e preços de Cadastros
    await page.getByRole("button", { name: "Cadastros", exact: true }).hover();
    const menu = page.getByRole("menu", { name: "Cadastros" });
    await expect(menu).toBeVisible();
    for (const s of ["Produtos", "Serviços", "Etiquetas de produtos", "Grupos, unidades e grades"]) await expect(menu.getByRole("menuitem", { name: s, exact: true })).toBeVisible();
    await menu.getByRole("menuitem", { name: "Produtos", exact: true }).click();
    await expect(page).toHaveURL(/\/itens\/produtos$/);
    await expect(page.getByText("Cadastre o primeiro produto")).toBeVisible();
  });

  test("cria grupo, grade e campo extra nas opções auxiliares", async () => {
    await page.goto("/itens/auxiliares");
    await page.getByRole("tab", { name: "Grupos de produtos" }).click();
    await page.getByRole("button", { name: "Novo grupo" }).click();
    await page.getByRole("dialog").getByRole("textbox").first().fill("Bebidas");
    await page.getByRole("dialog").getByRole("button", { name: "Salvar grupo" }).click();
    await expect(page.getByRole("cell", { name: "Bebidas", exact: true })).toBeVisible();

    await page.getByRole("tab", { name: "Grades e variações" }).click();
    await page.getByRole("button", { name: "Nova grade" }).click();
    const dlg = page.getByRole("dialog");
    await dlg.getByLabel("Nome da grade").fill("Sabor");
    await dlg.getByLabel("Variação 1").fill("Uva");
    await dlg.getByLabel("Variação 1").press("Enter");
    await dlg.getByLabel("Variação 2").fill("Laranja");
    await dlg.getByRole("button", { name: "Salvar grade" }).click();
    await expect(page.getByRole("cell", { name: "Sabor", exact: true })).toBeVisible();

    await page.getByRole("tab", { name: "Campos extras" }).click();
    await page.getByRole("button", { name: "Novo campo" }).click();
    await page.getByRole("dialog").getByRole("textbox").first().fill("Marca");
    await page.getByRole("dialog").getByRole("button", { name: "Salvar campo" }).click();
    await expect(page.getByRole("cell", { name: "Marca", exact: true })).toBeVisible();
  });

  test("cria produto: margem ↔ preço ao vivo, grupo e marca", async () => {
    await page.goto("/itens/produtos/novo");
    await page.getByTestId("nome").fill("Refrigerante 2 L");
    await page.getByLabel("Valor de custo").fill("5,00");
    await page.getByLabel("Despesas acessórias").fill("1,00");
    await expect(page.getByTestId("custo-final")).toHaveText("R$ 6,00");
    await expect(page.getByLabel("Preço Varejo")).toHaveValue("7,80"); // 6,00 + 30%
    await page.getByLabel("Preço Varejo").fill("9,00");
    await expect(page.getByLabel("Margem Varejo")).toHaveValue("50,00");
    await page.getByLabel("Grupo", { exact: true }).selectOption({ label: "Bebidas" });
    await page.getByLabel("Marca").fill("Gelada");
    await page.getByLabel(/^atual /).fill("2");
    await page.getByLabel(/^minimo /).fill("5");
    await page.getByTestId("salvar").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Refrigerante 2 L");
    await expect(page.getByText("R$ 9,00").first()).toBeVisible();
    await page.getByRole("tab", { name: "Estoque" }).click();
    await expect(page.getByText("Abaixo do mínimo")).toBeVisible();
  });

  test("valida e cria produto com variações", async () => {
    await page.goto("/itens/produtos/novo");
    await page.getByTestId("salvar").click();
    await expect(page.getByText("Informe o nome.")).toBeVisible();
    await page.getByTestId("nome").fill("Suco 1 L");
    await page.getByLabel("Valor de custo").fill("4");
    await page.getByRole("switch", { name: "Tem variações (grade)" }).click();
    await page.getByRole("button", { name: "Uva" }).click();
    await page.getByRole("button", { name: "Laranja" }).click();
    await page.getByRole("button", { name: "Gerar combinações" }).click();
    await expect(page.getByLabel("Variação 1")).toHaveValue("Uva");
    await page.getByLabel("Estoque da variação").first().fill("3");
    await page.getByTestId("salvar").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Suco 1 L");
    await page.getByRole("tab", { name: /Variações/ }).click();
    await expect(page.getByRole("cell", { name: "Laranja", exact: true })).toBeVisible();
  });

  test("lista: filtros de estoque, busca pela variação e marca", async () => {
    await page.goto("/itens/produtos");
    await expect(page.locator("tbody tr")).toHaveCount(2);
    await page.getByRole("button", { name: /Abaixo do mínimo/ }).click();
    await expect(page.locator("tbody tr")).toHaveCount(1);
    await expect(page.locator("tbody")).toContainText("Refrigerante");
    await page.getByRole("button", { name: /^Todos/ }).click();
    await page.getByTestId("busca-lista").fill("laranja");
    await expect(page.locator("tbody tr")).toHaveCount(1);
    await expect(page.locator("tbody")).toContainText("Suco 1 L");
    await page.getByTestId("busca-lista").fill("");
    await page.getByRole("button", { name: "Marca" }).click();
    await page.getByLabel("Marca").fill("gel");
    await page.getByLabel("Marca").press("Enter");
    await expect(page.locator("tbody tr")).toHaveCount(1);
    await expect(page.locator("tbody")).toContainText("Refrigerante");
  });

  test("ajuste de preços em massa", async () => {
    await page.goto("/itens/produtos");
    await page.getByRole("button", { name: "Mais" }).click();
    await page.getByRole("button", { name: "Ajustar preços em massa" }).click();
    const dlg = page.getByRole("dialog");
    await dlg.getByLabel("Produtos").selectOption({ label: "Grupo Bebidas" });
    await dlg.getByLabel("Percentual (%)").fill("10");
    await dlg.getByRole("button", { name: "Aplicar ajuste" }).click();
    await expect(page.getByText("Preços ajustados")).toBeVisible();
    await expect(page.locator("tbody")).toContainText("R$ 9,90");
  });

  test("serviço com valor de venda", async () => {
    await page.goto("/itens/servicos/novo");
    await page.getByTestId("nome").fill("Entrega em domicílio");
    await page.getByLabel("Valor de venda").fill("15");
    await page.getByTestId("salvar").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Entrega em domicílio");
    await page.goto("/itens/servicos");
    await expect(page.locator("tbody")).toContainText("R$ 15,00");
  });

  test("importa produtos de planilha", async () => {
    await page.goto("/itens/produtos/importar");
    const csv = "Produto;Categoria;Unidade;Custo;Preço;Estoque\nÁgua mineral 500 ml;Bebidas;UN;1,00;2,50;48\nSem unidade;;XYZ;1;2;1\n";
    await page.getByTestId("arquivo-importacao").setInputFiles({ name: "produtos.csv", mimeType: "text/csv", buffer: Buffer.from(csv) });
    await expect(page.getByText("Ligue as colunas aos campos")).toBeVisible();
    await page.getByTestId("conferir").click();
    await expect(page.getByText("1 prontas")).toBeVisible();
    const confirmacao = page.waitForResponse((r) => r.url().includes("/importacoes-itens/") && r.url().endsWith("/confirmar"));
    await page.getByTestId("confirmar-importacao").click();
    expect((await confirmacao).status()).toBe(200);
    await expect(page.getByRole("heading", { name: "1 importados" })).toBeVisible();
    await page.goto("/itens/produtos");
    await expect(page.locator("tbody")).toContainText("Água mineral 500 ml");
  });

  test("modelo de etiqueta e impressão", async () => {
    await page.goto("/itens/etiquetas");
    await page.getByRole("tab", { name: "Modelos" }).click();
    await page.getByTestId("novo-modelo").click();
    await page.getByTestId("nome-modelo").fill("Gôndola");
    await page.getByTestId("salvar-modelo").click();
    await expect(page.getByRole("cell", { name: "Gôndola", exact: true })).toBeVisible();
    await page.getByRole("tab", { name: "Gerar etiquetas" }).click();
    await page.getByLabel("Quantidade de etiquetas de Refrigerante 2 L").fill("3");
    await page.evaluate(() => (window.print = () => window.dispatchEvent(new Event("afterprint"))));
    await page.getByTestId("imprimir-etiquetas").click();
    await expect(page.getByTestId("imprimir-etiquetas")).toContainText("3 etiquetas");
  });

  test("MCP busca produtos e a outra empresa não vê nada", async () => {
    await page.goto("/configuracoes/chaves-api");
    await page.getByTestId("nova-chave").click();
    await page.getByRole("dialog").getByLabel("Nome").fill("Agente Itens");
    await page.getByRole("dialog").getByRole("button", { name: "Criar chave" }).click();
    const chave = (await page.getByTestId("chave-criada").textContent())!.trim();
    await page.getByRole("button", { name: "Pronto, guardei" }).click();
    const res = await page.request.post("/mcp", {
      headers: { Authorization: `Bearer ${chave}`, "Content-Type": "application/json", Accept: "application/json, text/event-stream" },
      data: { jsonrpc: "2.0", id: 1, method: "tools/call", params: { name: "buscar_produtos", arguments: { busca: "refrigerante" } } },
    });
    expect(res.ok()).toBeTruthy();
    expect(await res.text()).toContain("Refrigerante 2 L");

    await sairDaConta(page, false);
    await cadastrarEmpresa(page, `Concorrente Itens ${run}`, `outra.itens.${run}@nitrous.test`);
    await page.goto("/itens/produtos");
    await expect(page.getByText("Cadastre o primeiro produto")).toBeVisible();
    expect(erros, "erros de JavaScript na página").toEqual([]);
  });
});
