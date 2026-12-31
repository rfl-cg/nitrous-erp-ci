import { expect, test } from "@playwright/test";
import { semEstouroEmTodas } from "./helpers/layout";
import { hoje as hojeBR } from "./datas";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { abrirColunas } from "./helpers/relatorios";

// R-05 — Posição de estoque, Movimentações de estoque e Cotações, nos quatro perfis.

test("R-05 gera estoque, movimentações e cotações (cartões, colunas, filtros, exportação)", async ({ browser }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const page = await browser.newPage();
  try {
    const email = emailUnico("r05", test.info());
    await cadastrarEmpresa(page, "Relatório Estoque", email, { nome: "Admin R05" });
    const { get, post } = await apiLogada(page.request, email);
    const me = await get("/auth/me");
    const loja = me.loja_atual.id;
    const arroz = await post("/produtos", { nome: "Arroz R05", custo: "10,00", lojas: [{ loja_id: loja, minimo: "5", atual: "8" }] });
    await post("/produtos", { nome: "Feijão R05", custo: "5,00", lojas: [{ loja_id: loja, minimo: "2", atual: "2" }] });
    await post("/ajustes-estoque", { tipo: "saida", itens: [{ item_id: arroz.id, quantidade: "3" }] });
    const hoje = hojeBR();
    const forn = await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor R05", razao_social: "Fornecedor R05", documento: "04221987000125", email: "forn.r05@nitrous.test" });
    await post("/cotacoes", { data: hoje, fornecedores: [{ fornecedor_id: forn.id, email: "forn.r05@nitrous.test" }], itens: [{ item_id: arroz.id, quantidade: "10" }] });

    // Hub de Estoque: os três cartões novos
    await page.goto("/relatorios/estoque");
    for (const id of ["estoque", "movimentacoes-estoque", "cotacoes"]) await expect(page.getByTestId(`relatorio-${id}`)).toBeVisible();

    // Posição: cartões, colunas e saldo do arroz (8 − 3 = 5)
    await page.getByTestId("relatorio-estoque").click();
    await expect(page.getByRole("heading", { name: "Estoque", exact: true })).toBeVisible();
    const cartoes = page.getByTestId("rel-cartoes");
    await expect(cartoes).toContainText("Quantidade");
    await expect(cartoes).toContainText("Custo total");
    await expect(cartoes).toContainText("Total Varejo");
    await expect(page.getByTestId("rel-tabela")).toContainText("Arroz R05");
    await expect(page.getByTestId("rel-tabela")).toContainText("Feijão R05");
    await abrirColunas(page);
    await expect(page.getByTestId("rel-colunas-painel")).toContainText("Diferença");
    await expect(page.getByTestId("rel-colunas-painel")).toContainText("Varejo");
    await page.keyboard.press("Escape");
    await expect(page.getByTestId("rel-colunas-painel")).toBeHidden();
    await page.getByTestId("rel-busca").click();
    await expect(page.getByTestId("filtro-situacao_estoque")).toBeVisible();
    await page.getByTestId("rel-busca").click();
    await page.getByTestId("rel-exportar").click();
    const csv = page.waitForEvent("download");
    await page.getByTestId("rel-exportar-csv").click();
    expect((await csv).suggestedFilename()).toContain("relatorio-estoque");

    // Movimentações: resumo por produto
    await page.goto("/relatorios/estoque/movimentacoes-estoque");
    await expect(page.getByRole("heading", { name: "Movimentações de estoque", exact: true })).toBeVisible();
    await expect(page.getByTestId("rel-tabela")).toContainText("Arroz R05");
    await expect(page.getByTestId("rel-tabela")).toContainText("SEM GTIN");

    // Cotações
    await page.goto("/relatorios/estoque/cotacoes");
    await expect(page.getByRole("heading", { name: "Cotações", exact: true })).toBeVisible();
    await expect(page.getByTestId("rel-cartoes")).toContainText("Aguardando resposta");
    await expect(page.getByTestId("rel-tabela")).toContainText("Fornecedor R05");
    await expect(page.getByTestId("rel-tabela")).toContainText("Rascunho");

    // Sem estouro horizontal em nenhuma largura, nos dois temas
    await semEstouroEmTodas(page);
  } finally {
    await page.close();
  }
});
