import { expect, test, type Page } from "@playwright/test";
import { cadastrarEmpresa } from "./helpers/empresa";
import { escolherOpcao } from "./helpers/campos";
import { abrirPaginaVigiada } from "./helpers/erros-pagina";
import { respostaProblema } from "./helpers/falhar-rota";

// Etapa 2 — Estoque (movimentações, ajustes, transferências, compras, cotações e opções auxiliares) de ponta a ponta.

const run = Date.now().toString(36);

async function saldoNaPosicao(page: Page, produto: string) {
  await page.goto("/estoque/movimentacoes");
  const linha = page.getByTestId("linha-posicao").filter({ hasText: produto });
  await expect(linha).toBeVisible();
  return linha;
}

test.describe.serial("Estoque", () => {
  let page: Page;
  let erros: string[];
  test.beforeAll(async ({ browser }) => {
    ({ page, erros } = await abrirPaginaVigiada(browser));
  });
  test.afterAll(async () => page.close());

  test("dock abre o submenu de Estoque", async () => {
    await cadastrarEmpresa(page, `Mercado Estoque ${run}`, `estoque.${run}@nitrous.test`);
    await page.getByRole("button", { name: "Estoque", exact: true }).hover();
    const menu = page.getByRole("menu", { name: "Estoque" });
    await expect(menu).toBeVisible();
    for (const s of ["Movimentações", "Ajustes", "Transferências"]) await expect(menu.getByRole("menuitem", { name: s })).toBeVisible();
    // MENU-62: cotações e compras ganharam o próprio módulo no dock
    await page.getByRole("button", { name: "Compras", exact: true }).hover();
    const compras = page.getByRole("menu", { name: "Compras" });
    for (const s of ["Cotações", "Compras de produtos", "Compras de serviços", "Configurações de compras"]) await expect(compras.getByRole("menuitem", { name: s })).toBeVisible();
    await page.getByRole("button", { name: "Estoque", exact: true }).hover();
    await menu.getByRole("menuitem", { name: "Movimentações" }).click();
    await expect(page).toHaveURL(/\/estoque\/movimentacoes$/);
    await expect(page.getByText("Nenhum produto encontrado")).toBeVisible();
  });

  test("prepara produto, fornecedores e segunda loja", async () => {
    await page.goto("/itens/produtos/novo");
    await page.getByTestId("nome").fill("Café 500 g");
    await page.getByLabel("Valor de custo").fill("10,00");
    await page.getByLabel(/^atual /).fill("8");
    await page.getByTestId("salvar").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Café 500 g");
    for (const nome of ["Torrefação Alfa", "Torrefação Beta"]) {
      await page.goto("/cadastros/fornecedores/novo?completo=1");
      await page.getByTestId("nome").fill(nome);
      await page.getByTestId("salvar").click();
      await expect(page.getByRole("heading", { level: 1 })).toContainText(nome);
    }
    await page.goto("/configuracoes/lojas");
    await page.getByRole("button", { name: "Nova loja" }).click();
    // CNPJ-62: o CNPJ passou a ser o primeiro campo de «Nova loja»; o nome se acha pelo rótulo
    await page.getByRole("dialog").getByLabel("Nome", { exact: true }).fill("Loja Shopping");
    await page.getByRole("button", { name: "Criar loja" }).click();
    await expect(page.getByText("Loja Shopping")).toBeVisible();
  });

  test("posição de estoque e histórico do produto", async () => {
    const linha = await saldoNaPosicao(page, "Café 500 g");
    await expect(linha).toContainText("8");
    await linha.click();
    await expect(page.getByTestId("movimento").first()).toContainText("Saldo inicial");
    await expect(page.getByTestId("movimento").first()).toContainText("custo total R$ 80,00");
    await page.getByRole("button", { name: "Fechar" }).click();
  });

  // DUP-202: «Exportar posição de estoque» não tinha try/catch: a API que recusa sumia no console. Agora o toast de erro aparece,
  // e um 2º clique enquanto o 1º roda não faz outro pedido. A resposta fica presa num portão que o teste solta (não depende de tempo).
  test("Exportar a posição de estoque: a API recusa, o toast de erro aparece e o 2º clique não pede de novo", async () => {
    await page.goto("/estoque/movimentacoes");
    await expect(page.getByTestId("linha-posicao").first()).toBeVisible();
    let pedidos = 0;
    let soltar: () => void = () => {};
    const portao = new Promise<void>((r) => (soltar = r));
    const recusar = async (rota: import("@playwright/test").Route) => {
      pedidos++;
      await portao;
      await rota.fulfill(respostaProblema(409, "Conflito", { type: null, detail: "Exportação recusada no teste." }));
    };
    await page.route(/\/v1\/produtos\/exportar/, recusar);
    try {
      const mais = page.getByRole("button", { name: "Mais" });
      await mais.click();
      await page.getByText("Exportar posição de estoque").click();
      await mais.click(); // o menu fechou: reabre e clica de novo, ainda durante o 1º pedido
      const item = page.getByRole("button", { name: "Exportar posição de estoque" });
      await expect(item).toHaveAttribute("aria-disabled", "true");
      // `force`: o Playwright não clica em aria-disabled; a pessoa consegue, e o gancho é que ignora.
      await item.click({ force: true });
      await expect(page.locator(".toasts .toast").filter({ hasText: "Preparando o arquivo…" })).toBeVisible({ timeout: 10_000 }); // passou de 1 s preso
      soltar();
      await expect(page.locator(".toasts .toast.erro").filter({ hasText: "Exportação recusada no teste." })).toHaveCount(1);
      expect(pedidos).toBe(1);
    } finally {
      soltar();
      await page.unroute(/\/v1\/produtos\/exportar/, recusar);
    }
  });

  test("ajuste de entrada com troca de tipo confirmada", async () => {
    await page.goto("/estoque/ajustes");
    await expect(page.getByText(/Nenhum ajuste de estoque/)).toBeVisible();
    await page.getByTestId("novo-ajuste").click();
    await escolherOpcao(page, "Buscar produto por nome, código ou leitor", "café", /Café 500 g/);
    await page.getByLabel("Quantidade de Café 500 g").fill("5");
    await expect(page.getByTestId("total-ajuste")).toHaveText("R$ 50,00");
    // trocar o tipo pede confirmação e limpa a lista
    await page.getByRole("radio", { name: /Saída/ }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Cancelar" }).click();
    await expect(page.getByLabel("Quantidade de Café 500 g")).toHaveValue("5");
    await page.getByLabel("Observações").fill("Contagem de inventário");
    await page.getByTestId("salvar-ajuste").click();
    await expect(page.getByText(/Ajuste nº 1 salvo/)).toBeVisible();
    await expect(page.locator("tbody")).toContainText("Entrada");
    await expect(await saldoNaPosicao(page, "Café 500 g")).toContainText("13");
  });

  test("transferência entre lojas", async () => {
    await page.goto("/estoque/transferencias");
    await expect(page.getByText("Transfira estoque entre suas lojas")).toBeVisible();
    await page.goto("/estoque/transferencias/nova");
    await expect(page.getByLabel("Loja de destino")).toHaveValue(/.+/);
    await escolherOpcao(page, "Buscar produto por nome, código ou leitor", "café", /Café 500 g/);
    await page.getByLabel("Quantidade de Café 500 g").fill("3");
    await expect(page.getByTestId("total-transferencia")).toHaveText("R$ 30,00");
    await page.getByTestId("salvar-transferencia").click();
    await expect(page.getByText(/Transferência nº 1 salva/)).toBeVisible();
    await expect(page.locator("tbody")).toContainText("Loja Shopping");
    await expect(await saldoNaPosicao(page, "Café 500 g")).toContainText("10");
  });

  test("compra confirmada lança o estoque e cancelar estorna", async () => {
    await page.goto("/estoque/compras-produtos");
    await page.getByTestId("nova-compra").click();
    await escolherOpcao(page, "Fornecedor", "Alfa", /Torrefação Alfa/);
    await escolherOpcao(page, "Buscar produto por nome, código ou leitor", "café", /Café 500 g/);
    await page.getByLabel("Quantidade de Café 500 g").fill("10");
    await page.getByLabel("Valor de custo de Café 500 g").fill("9,00");
    await page.getByLabel("Valor do frete").fill("5");
    await expect(page.getByTestId("total-compra")).toHaveText("R$ 95,00");
    await expect(page.getByTestId("lanca")).toContainText("lança estoque e contas a pagar");
    await page.getByTestId("salvar-compra").click();
    await expect(page.getByText(/Compra nº 1 salva · estoque lançado/)).toBeVisible();
    await expect(page.getByTestId("linha-compra")).toContainText("Torrefação Alfa");
    await expect(await saldoNaPosicao(page, "Café 500 g")).toContainText("20");

    await page.goto("/estoque/compras-produtos");
    await page.getByTestId("linha-compra").first().click();
    await page.getByLabel("Alterar situação").selectOption({ label: "Cancelada" });
    await expect(page.getByText("Situação: Cancelada")).toBeVisible();
    await expect(await saldoNaPosicao(page, "Café 500 g")).toContainText("10");
  });

  test("cotação: fornecedor responde pelo link e a melhor resposta vira compra", async ({ browser }) => {
    await page.goto("/estoque/cotacoes");
    await expect(page.getByText("Nenhuma cotação cadastrada")).toBeVisible();
    await page.getByTestId("nova-cotacao").click();
    for (const [nome, mail] of [
      ["Alfa", "vendas@alfa.test"],
      ["Beta", "vendas@beta.test"],
    ]) {
      await escolherOpcao(page, "Adicionar fornecedor", nome, new RegExp(`Torrefação ${nome}`));
      await page.getByLabel(`E-mail de Torrefação ${nome}`).fill(mail);
    }
    await escolherOpcao(page, "Buscar produto ou serviço", "café", /Café 500 g/);
    await page.getByLabel("Quantidade de Café 500 g").fill("20");
    await page.getByTestId("enviar-cotacao").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Cotação nº 1");

    for (const [nome, preco] of [
      ["Alfa", "8,50"],
      ["Beta", "8,00"],
    ]) {
      const href = await page.getByTestId(`link-Torrefação ${nome}`).getAttribute("href");
      const forn = await browser.newPage(); // o fornecedor não tem login
      await forn.goto(href!);
      await expect(forn.getByRole("heading", { level: 1 })).toContainText(`Torrefação ${nome}`);
      await forn.getByLabel("Preço de Café 500 g").fill(preco);
      await forn.getByTestId("enviar-resposta").click();
      await expect(forn.getByTestId("resposta-ok")).toBeVisible();
      await forn.close();
    }
    await page.reload();
    await expect(page.getByTestId("comparativo").locator(".best").first()).toContainText("8,00");
    await page.getByTestId("gerar-Torrefação Beta").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Editar compra nº 2");
    await expect(page.getByLabel("Situação")).toHaveValue(/.+/);
    await expect(page.getByLabel("Situação").locator("option:checked")).toHaveText("Em aberto");
    await expect(page.getByTestId("total-compra")).toHaveText("R$ 160,00");
    await page.goto("/estoque/cotacoes");
    await expect(page.getByTestId("linha-cotacao")).toContainText("Compra gerada");
  });

  test("opções auxiliares: nova situação e configurações", async () => {
    await page.goto("/estoque/auxiliares");
    await page.getByTestId("nova-situacao").click();
    const dlg = page.getByRole("dialog");
    await dlg.getByLabel("Nome da situação").fill("Conferida");
    await dlg.getByLabel("Lançar estoque e financeiro").selectOption({ label: "Lança somente estoque" });
    await dlg.getByTestId("salvar-situacao").click();
    await expect(page.locator("tbody")).toContainText("Conferida");
    await expect(page.locator("tbody")).toContainText("Lança somente estoque");

    await page.getByRole("tab", { name: "Configurações", exact: true }).click();
    await page.getByLabel("Valor de custo nas compras").selectOption({ label: "Usar o custo da última compra" });
    await page.getByTestId("salvar-config").click();
    await expect(page.getByText("Configurações salvas")).toBeVisible();
    await page.reload();
    await page.getByRole("tab", { name: "Configurações", exact: true }).click();
    await expect(page.getByLabel("Valor de custo nas compras")).toHaveValue("ultimo");
    expect(erros, "erros de JavaScript na página").toEqual([]);
  });
});
