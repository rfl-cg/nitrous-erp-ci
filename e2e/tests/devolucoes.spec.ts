import { hoje } from "./datas";
import { expect, test, type Page } from "@playwright/test";
import { ateRevisar, continuar } from "./helpers/pedido-passos";
import { apiLogada, cadastrarEmpresa, SENHA } from "./helpers/empresa";
import { abrirPaginaVigiada } from "./helpers/erros-pagina";
import { alertaDaTela } from "./helpers/aviso";

// Etapa 3.3 — Trocas, devoluções e vale-compras: assistente, vale como forma de pagamento na venda.

const run = Date.now().toString(36);
const EMAIL = `devolucoes.${run}@nitrous.test`;

test.describe.serial("Trocas, devoluções e vale-compras", () => {
  let page: Page;
  let api: Awaited<ReturnType<typeof apiLogada>>;
  let arroz = "";
  let vale = "";
  let erros: string[];
  const saldoVale = async (codigo: string) => (await api.chamar("GET", `/vales-compra/codigo/${codigo}`)).saldo as string;
  const estoque = async () => (await api.chamar("GET", `/vendas/item/${arroz}`)).estoque as string;

  test.beforeAll(async ({ browser }) => {
    ({ page, erros } = await abrirPaginaVigiada(browser));
  });
  test.afterAll(async () => page.close());

  test("dock tem Trocas e devoluções e Vale-compras; a lista começa vazia", async () => {
    await cadastrarEmpresa(page, `Mercado Devolucao ${run}`, EMAIL, { nome: "Admin Devolucao" });
    await page.getByRole("button", { name: "Vendas", exact: true }).hover();
    const menu = page.getByRole("menu", { name: "Vendas" });
    for (const s of ["Trocas e devoluções", "Vale-compras"]) await expect(menu.getByRole("menuitem", { name: s, exact: true })).toBeVisible();
    await menu.getByRole("menuitem", { name: "Trocas e devoluções" }).click();
    await expect(page).toHaveURL(/\/vendas\/devolucoes$/);
    await expect(page.getByText("Nenhuma troca ou devolução")).toBeVisible();
  });

  test("prepara cliente, produto e uma venda de 3 unidades", async () => {
    api = await apiLogada(page.request, EMAIL);
    const lojas = await api.chamar("GET", "/lojas");
    await api.chamar("POST", "/clientes", { tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", email: `cliente.${run}@nitrous.test` });
    arroz = (await api.chamar("POST", "/produtos", { nome: "Arroz 5 kg", custo: "10,00", lojas: [{ loja_id: lojas[0].id, atual: "8" }] })).id;
    const cli = (await api.chamar("GET", "/clientes?q=Serra")).items[0].id;
    const venda = await api.chamar("POST", "/vendas", { cliente_id: cli, data: hoje(), itens: [{ item_id: arroz, quantidade: "3" }] });
    for (const conta of (await api.chamar("GET", `/financeiro/contas-a-receber?origem=venda&origem_id=${venda.id}`)).items) {
      await api.chamar("POST", `/financeiro/contas-a-receber/${conta.id}/baixas`, {});
    }
    expect(await estoque()).toBe("5.000");
  });

  test("Gerar devolução na lista de vendas: devolve 1 unidade em vale-compra", async () => {
    await page.goto("/vendas");
    await expect(page.getByTestId("linha-venda")).toHaveCount(1);
    await page.getByLabel("Ações do nº 1").click();
    await page.getByTestId("gerar-devolucao").click();
    await expect(page).toHaveURL(/\/vendas\/devolucoes\/nova/);
    await expect(page.getByRole("heading", { name: /Devolução da venda nº 1/ })).toBeVisible();
    await expect(page.getByText("sem print").first()).toBeVisible();
    await page.getByLabel("Quantidade a devolver de Arroz 5 kg").fill("1");
    await page.getByTestId("destino-vale").click();
    await page.getByTestId("confirmar-devolucao").click();
    const feita = page.getByTestId("devolucao-feita");
    await expect(feita).toContainText("Devolução nº 1 registrada");
    await expect(feita).toContainText("R$ 13,00");
    vale = (await page.getByTestId("codigo-vale").textContent())!.trim();
    expect(vale).toMatch(/^VC-[A-Z0-9]{8}$/);
    expect(await estoque()).toBe("6.000");
    expect(await saldoVale(vale)).toBe("13.00");
  });

  test("lista de devoluções e aba da venda", async () => {
    await page.goto("/vendas/devolucoes");
    await expect(page.getByTestId("linha-devolucao")).toHaveCount(1);
    await expect(page.getByTestId("linha-devolucao")).toContainText("Comercial Serra");
    await expect(page.getByTestId("linha-devolucao")).toContainText(vale);
    const lista = await api.chamar("GET", "/vendas");
    await page.goto(`/vendas/${lista.items[0].id}`);
    await page.getByRole("tab", { name: "Devoluções" }).click();
    await expect(page.getByText(`Devolução nº 1`)).toBeVisible();
  });

  test("não devolve mais do que o vendido", async () => {
    await page.goto("/vendas/devolucoes/nova");
    await page.getByTestId("numero-venda").fill("1");
    await page.getByTestId("buscar-venda").click();
    await expect(page.getByRole("heading", { name: /Devolução da venda nº 1/ })).toBeVisible();
    await page.getByLabel("Quantidade a devolver de Arroz 5 kg").fill("5");
    await page.getByTestId("confirmar-devolucao").click();
    await expect(alertaDaTela(page)).toContainText("é possível devolver no máximo 2");
    // a venda inexistente avisa no primeiro passo
    await page.goto("/vendas/devolucoes/nova");
    await page.getByTestId("numero-venda").fill("999");
    await page.getByTestId("buscar-venda").click();
    await expect(page.getByText("Não há venda nº 999")).toBeVisible();
  });

  test("troca: gera o vale e abre a venda nova pagando com ele", async () => {
    await page.goto("/vendas/devolucoes/nova");
    await page.getByLabel("Tipo de movimentação").selectOption("troca");
    await page.getByTestId("numero-venda").fill("1");
    await page.getByTestId("buscar-venda").click();
    await page.getByLabel("Quantidade a devolver de Arroz 5 kg").fill("1");
    await expect(page.getByTestId("destino-estorno")).toBeDisabled();
    await page.getByTestId("confirmar-devolucao").click();
    await expect(page.getByTestId("devolucao-feita")).toContainText("Troca nº 2 registrada");
    const trocaVale = (await page.getByTestId("codigo-vale").textContent())!.trim();
    await page.getByTestId("vender-com-vale").click();
    await expect(page).toHaveURL(/\/vendas\/novo/);
    // pedido em passos: o cliente do vale já vem escolhido (passo 1); os itens ficam no passo 2 e o vale no passo 3
    await expect(page.getByTestId("cliente-escolhido")).toBeVisible();
    await continuar(page);
    await page.getByLabel("Buscar produto por nome, código ou leitor").last().fill("Arroz");
    await page.getByRole("option", { name: /Arroz 5 kg/ }).first().click();
    await expect(page.getByTestId("total-pedido")).toHaveText("R$ 13,00");
    await continuar(page);
    await expect(page.getByLabel("Código do vale-compra")).toHaveValue(trocaVale);
    await expect(page.getByText("saldo R$ 13,00")).toBeVisible();
    await ateRevisar(page);
    await page.getByTestId("salvar-pedido").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Venda nº 2");
    expect(await saldoVale(trocaVale)).toBe("0.00");
    expect(await estoque()).toBe("6.000"); // 5 + 1 + 1 devolvidas − 1 vendida
  });

  test("vale avulso para qualquer pessoa", async () => {
    await page.goto("/vendas/vale-compras");
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Vale-compras");
    await page.getByTestId("novo-vale").click();
    await page.getByLabel("Valor do vale").fill("30");
    await page.getByTestId("emitir-vale").click();
    await expect(page.getByText(/Vale VC-[A-Z0-9]{8} emitido/)).toBeVisible();
    await expect(page.getByTestId("linha-vale")).toHaveCount(3);
    await expect(page.getByTestId("linha-vale").first()).toContainText("Qualquer pessoa");
    await expect(page.getByTestId("linha-vale").first()).toContainText("R$ 30,00");
    vale = (await api.chamar("GET", "/vales-compra?situacao=ativo&per_page=100")).items.find((v: { origem: string }) => v.origem === "avulso").codigo;
  });

  test("sem erros no console", async () => {
    expect(erros).toEqual([]);
  });
});
