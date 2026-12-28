import { expect, test, type Page } from "@playwright/test";
import { ateRevisar, continuar, irAoPasso } from "./helpers/pedido-passos";
import { apiLogada, cadastrarEmpresa } from "./helpers/empresa";
import { escolherOpcao } from "./helpers/campos";
import { abrirPaginaVigiada } from "./helpers/erros-pagina";

// Etapa 3.1 — Orçamentos + Vendas (o mesmo documento) de ponta a ponta.

const run = Date.now().toString(36);
const EMAIL = `vendas.${run}@nitrous.test`;

test.describe.serial("Vendas", () => {
  let page: Page;
  let api: Awaited<ReturnType<typeof apiLogada>>;
  let arroz = "";
  let coco = "";
  let vendaId = "";
  let erros: string[];
  test.beforeAll(async ({ browser }) => {
    ({ page, erros } = await abrirPaginaVigiada(browser));
  });
  test.afterAll(async () => page.close());

  const saldo = async (id: string) => (await api.get(`/vendas/item/${id}`)).estoque as string;

  test("dock abre o submenu de Vendas", async () => {
    await cadastrarEmpresa(page, `Mercado Vendas ${run}`, EMAIL);
    await page.getByRole("button", { name: "Vendas", exact: true }).hover();
    const menu = page.getByRole("menu", { name: "Vendas" });
    await expect(menu).toBeVisible();
    for (const s of ["Orçamentos", "Vendas", "Configurações de vendas"]) await expect(menu.getByRole("menuitem", { name: s, exact: true })).toBeVisible();
    await menu.getByRole("menuitem", { name: "Orçamentos" }).click();
    await expect(page).toHaveURL(/\/orcamentos$/);
    await expect(page.getByText("Nenhum orçamento")).toBeVisible();
  });

  test("prepara cliente e produtos (com grade)", async () => {
    api = await apiLogada(page.request, EMAIL);
    const lojas = await api.get("/lojas");
    const loja = lojas[0].id;
    await api.post("/clientes", { tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", email: `cliente.${run}@nitrous.test` });
    const a = await api.post("/produtos", { nome: "Arroz 5 kg", custo: "10,00", lojas: [{ loja_id: loja, atual: "8" }] });
    arroz = a.id;
    const s = await api.post("/produtos", {
      nome: "Sabonete",
      custo: "2,00",
      lojas: [{ loja_id: loja }],
      possui_variacoes: true,
      variacoes: [
        { variacao: "Coco", estoque: [{ loja_id: loja, atual: "3" }] },
        { variacao: "Limão", estoque: [{ loja_id: loja, atual: "4" }] },
      ],
    });
    coco = s.variacoes[0].id;
  });

  test("cria o orçamento com variação e tabela de preço", async () => {
    await page.goto("/orcamentos");
    await expect(page.getByText("Nenhum orçamento")).toBeVisible();
    await page.locator("body").click({ position: { x: 5, y: 300 } });
    await page.keyboard.press("n");
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("Novo orçamento");
    await escolherOpcao(page, "Cliente", "Serra", /Mercado Serra/);
    await page.getByLabel("Validade").fill("10 dias");
    await page.getByLabel("Introdução da proposta").fill("Segue a nossa proposta.");
    await continuar(page);
    await escolherOpcao(page, "Buscar produto por nome, código ou leitor", "Arroz", /Arroz 5 kg/);
    await page.getByLabel("Quantidade de Arroz 5 kg").fill("2");
    await escolherOpcao(page, "Buscar produto por nome, código ou leitor", "Limão", /Sabonete - Limão/);
    // troca a variação na própria linha
    await page.getByLabel("Variação de Sabonete").selectOption({ label: "Coco (3)" });
    await expect(page.getByLabel("Tipo (valor de venda) de Arroz 5 kg")).toHaveValue(/.+/);
    await page.getByLabel("Desconto de Sabonete").fill("10");
    await page.getByRole("row", { name: /Sabonete/ }).getByRole("button", { name: "%" }).click();
    // Arroz: custo 10, Varejo 30% = 13,00 × 2 = 26,00; Sabonete: 2,60 − 10% = 2,34
    await expect(page.getByTestId("total-pedido")).toHaveText("R$ 28,34");
    await ateRevisar(page);
    await page.getByTestId("salvar-pedido").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Orçamento nº 1");
    await expect(page.getByText("Em aberto").first()).toBeVisible();
    await expect(page.getByTestId("valor-pedido")).toContainText("28,34");
    expect(await saldo(arroz)).toBe("8.000");
  });

  test("com uma janela aberta na lista, «n» não sai dela (DUP-120)", async () => {
    const detalhe = page.url();
    await page.goto("/orcamentos");
    await page.getByRole("button", { name: "Ações do nº 1" }).click();
    await page.getByRole("button", { name: "Excluir", exact: true }).click();
    const janela = page.getByRole("dialog");
    await expect(janela).toContainText("Excluir");
    await page.keyboard.press("n");
    await expect(page).toHaveURL(/\/orcamentos$/);
    await expect(janela).toBeVisible();
    await janela.getByRole("button", { name: "Cancelar" }).click();
    await expect(janela).toBeHidden();
    // sem a janela, o atalho volta a valer
    await page.locator("body").click({ position: { x: 5, y: 300 } });
    await page.keyboard.press("n");
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("Novo orçamento");
    await page.goto(detalhe);
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Orçamento nº 1");
  });

  test("situação que sugere a venda e gerar venda converte o mesmo documento", async () => {
    await page.getByTestId("acoes-pedido").click();
    await page.getByLabel("Alterar situação").selectOption({ label: "Concretizado" });
    await expect(page.getByText("Gerar a venda agora?")).toBeVisible();
    await page.getByRole("button", { name: "Gerar venda" }).click();
    await expect(page).toHaveURL(/\/vendas\/[0-9a-f-]+$/);
    vendaId = page.url().split("/").pop()!;
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Venda nº 1");
    // dentro do <main>: a região «anuncio-rota» (A11Y-09, fora do main) repete o título da tela, que inclui esse texto
    await expect(page.locator("main").getByText("do orçamento nº 1")).toBeVisible();
    await expect(page.getByText("Baixado", { exact: true })).toBeVisible();
    expect(await saldo(arroz)).toBe("6.000");
    expect(await saldo(coco)).toBe("2.000");
    // as duas listas mostram o documento
    await page.goto("/orcamentos");
    await expect(page.getByTestId("linha-orcamento")).toContainText("→ venda 1");
    await page.goto("/vendas");
    await expect(page.getByTestId("linha-venda")).toHaveCount(1);
    await expect(page.getByTestId("linha-venda")).toContainText("Concretizada");
  });

  test("venda concretizada fica com os itens travados", async () => {
    await page.goto(`/vendas/${vendaId}/editar`);
    await expect(page.getByTestId("aviso-travado")).toBeVisible();
    // o pedido salvo abre no passo 4 (revisão); os itens ficam no passo 2
    await expect(page.getByTestId("passo-4")).toHaveAttribute("aria-current", "step");
    await irAoPasso(page, 2);
    await expect(page.getByLabel("Quantidade de Arroz 5 kg")).toBeDisabled();
    await irAoPasso(page, 4);
    await page.getByLabel("Observação", { exact: true }).fill("Entregar pela manhã");
    await page.getByTestId("salvar-pedido").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Venda nº 1");
    await expect(page.getByText("Entregar pela manhã")).toBeVisible();
    expect(await saldo(arroz)).toBe("6.000");
  });

  test("o cliente abre o link sem login", async ({ browser }) => {
    const link = await page.getByTestId("link-pedido").getAttribute("href");
    const ctx = await browser.newContext();
    const anon = await ctx.newPage();
    await anon.goto(link!);
    await expect(anon.getByTestId("documento")).toContainText("Pedido de venda nº 1");
    await expect(anon.getByTestId("documento")).toContainText("Sabonete - Coco");
    await expect(anon.getByTestId("documento")).toContainText("R$ 28,34");
    await anon.evaluate(() => { document.documentElement.dataset.ui = 'celular'; });
    await anon.getByRole('button', { name: 'Imprimir ou salvar em PDF' }).click();
    const folha = anon.getByRole('dialog', { name: 'Imprimir e compartilhar' });
    await expect(folha.getByRole('button', { name: 'Compartilhar', exact: true })).toBeVisible();
    await expect(folha.getByLabel('Texto para compartilhar')).toHaveValue(link!);

    await ctx.close();
  });

  test("opções auxiliares: canal novo aparece no formulário", async () => {
    await page.goto("/vendas/auxiliares");
    await page.getByRole("tab", { name: "Canais" }).click();
    await page.getByRole("button", { name: "Novo canal de venda" }).click();
    await page.getByLabel("Nome do canal").fill("WhatsApp");
    await page.getByRole("button", { name: "Salvar", exact: true }).click();
    await expect(page.getByRole("cell", { name: "WhatsApp", exact: true })).toBeVisible();
    await page.goto("/vendas/novo");
    await expect(page.getByLabel("Canal de venda").locator("option", { hasText: "WhatsApp" })).toHaveCount(1);
  });

  test("excluir a venda devolve o estoque e o documento volta a ser orçamento", async () => {
    await page.goto(`/vendas/${vendaId}`);
    await page.getByTestId("acoes-pedido").click();
    await page.getByLabel("Alterar situação").selectOption({ label: "Em aberto" });
    await expect(page.getByText("Não baixado", { exact: true })).toBeVisible();
    expect(await saldo(arroz)).toBe("8.000");
    await page.getByTestId("acoes-pedido").click();
    await page.getByRole("button", { name: "Excluir venda" }).click();
    await page.getByRole("button", { name: "Excluir", exact: true }).click();
    await expect(page).toHaveURL(/\/vendas$/);
    await page.goto(`/orcamentos/${vendaId}`);
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Orçamento nº 1");
    expect(erros).toEqual([]);
  });
});
